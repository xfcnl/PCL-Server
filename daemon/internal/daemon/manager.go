// Package daemon 管理 Minecraft 服务器实例的生命周期与日志流。
// 多实例：Manager 只负责单个实例的进程；实例集合与注册表见 Hub（hub.go）。
package daemon

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Status 实例运行状态。
type Status string

const (
	StatusStopped  Status = "stopped"
	StatusStarting Status = "starting"
	StatusRunning  Status = "running"
	StatusStopping Status = "stopping"
)

// stopGrace 优雅停止的最长等待时间，超时后强制结束进程。
const stopGrace = 20 * time.Second

// Config 单实例运行配置（从注册表行转换而来）。
type Config struct {
	Name       string `json:"name"`
	Type       string `json:"type,omitempty"`       // 服务端类型（Paper / Fabric / Forge …），决定资源目录与启动方式
	McVersion  string `json:"mcVersion,omitempty"`  // Minecraft 版本，过滤模组 / 插件版本、匹配 Java 用
	LaunchArgs string `json:"launchArgs,omitempty"` // Forge / NeoForge 启动参数文件（相对 ServerDir）；为空时启动时自动查找
	JavaPath   string `json:"javaPath"`
	ServerDir  string `json:"serverDir"`
	Jar        string `json:"jar"`
	JvmArgs    string `json:"jvmArgs"`
	MaxRamMB   int    `json:"maxRamMb"`
	MinRamMB   int    `json:"minRamMb"`
}

// Prop 是 server.properties 里的一条键值。
type Prop struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Manager 管理单个实例的进程与日志广播。
type Manager struct {
	mu     sync.RWMutex
	cfg    Config
	cmd    *exec.Cmd
	stdin  io.Writer
	st     Status
	pid    int
	exited chan struct{} // 进程退出（含清理完成）后关闭

	tail   bytes.Buffer
	tailMu sync.Mutex

	subs  map[chan []byte]bool
	subMu sync.Mutex

	// 模组安装进度（仅本实例）
	modMu   sync.Mutex
	modBusy bool
	modText string

	// 模组 / 插件来源索引（.pcl-mods.json）读写锁
	idxMu sync.Mutex

	// 资源监控：进程 CPU / 内存采样基线（Stats 使用）
	statMu sync.Mutex
	stat   statsTracker

	// 在线玩家（从控制台输出解析，Players 使用）
	playersMu sync.Mutex
	players   []string
}

// NewManager 用给定配置创建实例管理器（不负责持久化，持久化在注册表）。
func NewManager(cfg Config) *Manager {
	if cfg.Jar == "" {
		cfg.Jar = "server.jar"
	}
	if cfg.MaxRamMB <= 0 {
		cfg.MaxRamMB = 2048
	}
	if cfg.MinRamMB <= 0 {
		cfg.MinRamMB = 512
	}
	return &Manager{cfg: cfg, st: StatusStopped, subs: make(map[chan []byte]bool)}
}

// propertiesPath 返回 server.properties 的完整路径。
func (m *Manager) propertiesPath() string {
	dir := m.cfg.ServerDir
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "server.properties")
}

// Properties 读取 server.properties 为键值列表（跳过注释与空行）。
// 格式规范只有 "=" 分隔，不做 ":" 回退以免破坏含冒号的值。
func (m *Manager) Properties() ([]Prop, error) {
	m.mu.RLock()
	path := m.propertiesPath()
	m.mu.RUnlock()
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("server.properties 不存在（服务器至少成功启动过一次才会生成）")
		}
		return nil, err
	}
	var props []Prop
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "!") {
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		props = append(props, Prop{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v)})
	}
	return props, nil
}

// SaveProperties 把键值列表写回 server.properties。
// 注意：注释行不会保留（Minecraft 会在下次启动时重新生成标准头部）。
func (m *Manager) SaveProperties(props []Prop) error {
	m.mu.RLock()
	path := m.propertiesPath()
	m.mu.RUnlock()
	var sb strings.Builder
	sb.WriteString("#Minecraft server properties\n")
	for _, p := range props {
		k := strings.TrimSpace(p.Key)
		if k == "" {
			continue
		}
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(p.Value)
		sb.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		return fmt.Errorf("写入 server.properties 失败: %w", err)
	}
	return nil
}

// Status 当前状态。
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.st
}

// Pid 运行中的进程号，未运行返回 0。
func (m *Manager) Pid() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pid
}

// Config 当前配置快照。
func (m *Manager) Config() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

// SetConfig 更新配置（仅停止状态；持久化由调用方写注册表）。
func (m *Manager) SetConfig(cfg Config) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st != StatusStopped {
		return
	}
	if cfg.Jar == "" {
		cfg.Jar = "server.jar"
	}
	if cfg.MaxRamMB <= 0 {
		cfg.MaxRamMB = 2048
	}
	if cfg.MinRamMB <= 0 {
		cfg.MinRamMB = 512
	}
	m.cfg = cfg
}

// Subscribe 订阅日志流。返回接收 channel 与取消函数；取消后应停止使用。
func (m *Manager) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, 512)
	m.subMu.Lock()
	m.subs[ch] = true
	m.subMu.Unlock()
	cancel := func() {
		m.subMu.Lock()
		if _, ok := m.subs[ch]; ok {
			delete(m.subs, ch)
			close(ch)
		}
		m.subMu.Unlock()
	}
	return ch, cancel
}

// Tail 最近日志文本（最多约 256KB）。
func (m *Manager) Tail() string {
	m.tailMu.Lock()
	defer m.tailMu.Unlock()
	return m.tail.String()
}

// EulaState 检查实例目录 eula.txt：返回 "true"/"false"（存在但未同意）/"absent"。
func (m *Manager) EulaState() string {
	b, err := os.ReadFile(m.eulaPath())
	if err != nil {
		return "absent"
	}
	if strings.Contains(strings.ToLower(string(b)), "eula=true") {
		return "true"
	}
	return "false"
}

// WriteEula 写入 eula=true（须由用户显式同意后调用）。
func (m *Manager) WriteEula() error {
	return os.WriteFile(m.eulaPath(), []byte("eula=true\n"), 0o644)
}

func (m *Manager) eulaPath() string {
	dir := m.cfg.ServerDir
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "eula.txt")
}

// startArgs 组装启动参数（不含 java 可执行文件本身）：
// 内存参数 + 额外 JVM 参数，然后按类型拼接启动方式——
// Forge / NeoForge 用 `@libraries/.../win_args.txt`（或 unix_args.txt）+ nogui，
// 其余类型用 `-jar <jar> nogui`。
func startArgs(cfg Config, dir string) ([]string, error) {
	launchArgs := strings.TrimSpace(cfg.LaunchArgs)
	if launchArgs == "" && IsInstallerType(cfg.Type) {
		launchArgs = FindLaunchArgs(dir)
	}
	args := []string{
		fmt.Sprintf("-Xmx%dM", cfg.MaxRamMB),
		fmt.Sprintf("-Xms%dM", cfg.MinRamMB),
	}
	args = append(args, strings.Fields(cfg.JvmArgs)...)
	if launchArgs != "" {
		// 参数文件路径相对实例目录（进程工作目录）；Java 的 @参数文件 按工作目录解析
		argPath := launchArgs
		if filepath.IsAbs(argPath) {
			if rel, rerr := filepath.Rel(dir, argPath); rerr == nil {
				argPath = rel
			}
		}
		if _, err := os.Stat(filepath.Join(dir, argPath)); err != nil {
			return nil, fmt.Errorf("找不到启动参数文件 %s: %w", launchArgs, err)
		}
		args = append(args, "@"+filepath.ToSlash(argPath), "nogui")
		return args, nil
	}
	jar := cfg.Jar
	if jar == "" {
		jar = "server.jar"
	}
	jarPath := jar
	if !filepath.IsAbs(jarPath) {
		jarPath = filepath.Join(dir, jar)
	}
	if _, err := os.Stat(jarPath); err != nil {
		if IsInstallerType(cfg.Type) {
			return nil, fmt.Errorf("找不到服务端 jar %s，也没有找到 Forge / NeoForge 启动参数文件（libraries/.../%s）: %w", jarPath, LaunchArgsFileName(), err)
		}
		return nil, fmt.Errorf("找不到服务端 jar %s: %w", jarPath, err)
	}
	args = append(args, "-jar", jarPath, "nogui")
	return args, nil
}

// Start 启动服务器进程。
// acceptEula=false 且尚未同意 EULA 时拒绝启动（绝不代签）。
// 生命周期由 Manager 自管：调用方不要传入与请求绑定的 ctx。
func (m *Manager) Start(ctx context.Context, acceptEula bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st != StatusStopped {
		return fmt.Errorf("实例当前状态为 %s，无法启动", m.st)
	}
	// EULA 检查
	if st := m.EulaState(); st != "true" {
		if !acceptEula {
			return errors.New("尚未同意 Minecraft EULA（eula.txt 缺失或未同意）。请阅读 https://aka.ms/MinecraftEULA 后以 acceptEula=true 重试")
		}
		if err := m.WriteEula(); err != nil {
			return fmt.Errorf("写入 eula.txt 失败: %w", err)
		}
	}

	java := m.cfg.JavaPath
	if java == "" || java == "auto" {
		// 自动模式：在检测到的 Java 里按实例 MC 版本挑一个（优先主版本完全一致）；
		// 一个都没匹配上时退回 PATH 里的 java（保持旧行为，失败时由 Java 自己报错）。
		java = "java"
		if inst := pickJavaFor(ctx, m.cfg.McVersion); inst != nil {
			java = inst.Path
		}
	}
	if _, err := exec.LookPath(java); err != nil {
		return fmt.Errorf("找不到 Java 可执行文件: %w", err)
	}
	dir := m.cfg.ServerDir
	if dir == "" {
		dir = "."
	}

	// 启动方式：Forge / NeoForge（1.17+）通过 @libraries/.../win_args.txt（或 unix_args.txt）启动，
	// 其它类型通过 -jar server.jar 启动。
	args, err := startArgs(m.cfg, dir)
	if err != nil {
		return err
	}
	m.logLine("启动: " + java + " " + strings.Join(args, " "))

	cmd := exec.CommandContext(ctx, java, args...)
	cmd.Dir = dir
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = pw.Close()
		return fmt.Errorf("创建输入管道失败: %w", err)
	}

	m.cmd = cmd
	m.stdin = stdin
	m.exited = make(chan struct{})
	m.st = StatusStarting
	if err := cmd.Start(); err != nil {
		m.st = StatusStopped
		m.cmd = nil
		m.stdin = nil
		close(m.exited)
		_ = pw.Close()
		return fmt.Errorf("启动失败: %w", err)
	}
	m.pid = cmd.Process.Pid
	m.logLine(fmt.Sprintf("[进程已启动 pid=%d，等待 Done…]", m.pid))
	// 资源监控与玩家状态随新进程重新开始（启动前清掉上一次的残留）
	m.statMu.Lock()
	m.stat = statsTracker{}
	m.statMu.Unlock()
	m.setPlayers(nil)

	go m.readOutput(pr)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		if err != nil {
			m.logLine(fmt.Sprintf("[进程异常退出: %v]", err))
		}
		m.mu.Lock()
		if m.st != StatusStopped {
			m.st = StatusStopped
		}
		m.pid = 0
		m.cmd = nil
		m.stdin = nil
		m.mu.Unlock()
		m.setPlayers(nil)
		close(m.exited)
		m.logLine("[进程已退出]")
	}()
	return nil
}

// Stop 优雅停止：先向 stdin 发送 stop 命令让 Minecraft 正常保存退出，
// 超过 stopGrace 未退出才强制 Kill，避免存档损坏。
func (m *Manager) Stop() error {
	m.mu.Lock()
	if m.cmd == nil || m.st == StatusStopped {
		m.mu.Unlock()
		return errors.New("没有运行中的实例")
	}
	p := m.cmd.Process
	stdin := m.stdin
	exited := m.exited
	m.st = StatusStopping
	m.mu.Unlock()

	m.logLine("[停止] 已发送 stop 命令，等待进程保存退出…")
	if stdin != nil {
		_, _ = io.WriteString(stdin, "stop\n")
	}

	select {
	case <-exited:
		m.logLine("[已停止]")
		return nil
	case <-time.After(stopGrace):
	}

	m.logLine(fmt.Sprintf("[停止] %v 内未退出，强制结束进程树", stopGrace))
	if err := killTree(p); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("停止失败: %w", err)
	}
	select {
	case <-exited:
		m.logLine("[已停止]")
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("进程未响应强制结束")
	}
}

// killTree 强制结束整个进程树。
// Fabric/Forge 等启动器是父 JVM 拉起子 JVM 的结构，单纯 Kill 只杀父亲，
// 子进程会变成孤儿（还攥着 stdout 管道让 Wait 卡死），必须整树清除。
func killTree(p *os.Process) error {
	if runtime.GOOS == "windows" {
		// taskkill /F /T：连同全部子进程一起结束。
		// 进程可能已自行退出（taskkill 报错），忽略其错误——
		// 最终以 Wait/exited 通道为准。
		_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(p.Pid)).Run()
		return nil
	}
	return p.Kill()
}

// SendCommand 向运行中的服务器控制台写入一行命令（自动补换行）。
func (m *Manager) SendCommand(line string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.stdin == nil || m.st != StatusRunning {
		return errors.New("没有运行中的实例")
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return errors.New("命令为空")
	}
	if _, err := io.WriteString(m.stdin, line+"\n"); err != nil {
		return fmt.Errorf("发送失败: %w", err)
	}
	return nil
}

// doneRe 匹配 Minecraft 服务端就绪日志（允许行首带控制台时间戳前缀），
// 如 "Done (12.345s)! For help, type \"help\""。
var doneRe = regexp.MustCompile(`Done \([\d.]+s?\)!`)

func (m *Manager) readOutput(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		m.logLineBytes(line)
		// 资源监控：从控制台输出识别玩家进出与 list 结果
		m.observePlayerLine(line)
		// 日志出现 Done 表示服务端完成加载：starting → running
		if doneRe.Match(bytes.TrimSpace(line)) {
			m.mu.Lock()
			if m.st == StatusStarting {
				m.st = StatusRunning
			}
			m.mu.Unlock()
		}
	}
}

func (m *Manager) logLine(s string) { m.logLineBytes([]byte(s)) }

func (m *Manager) logLineBytes(b []byte) {
	data := append([]byte{}, b...)

	m.tailMu.Lock()
	m.tail.Write(data)
	m.tail.WriteByte('\n')
	if m.tail.Len() > 256*1024 {
		n := copy(m.tail.Bytes(), m.tail.Bytes()[128*1024:])
		m.tail.Truncate(n)
	}
	m.tailMu.Unlock()

	m.subMu.Lock()
	for ch := range m.subs {
		select {
		case ch <- data:
		default: // 订阅者太慢就丢，不阻塞
		}
	}
	m.subMu.Unlock()

	if len(data) > 0 {
		logf("[server] %s", strings.TrimSpace(string(data)))
	}
}

// LogLinef 向日志流写入一条格式化日志（供上层模块使用）。
func (m *Manager) LogLinef(format string, a ...any) { m.logLine(fmt.Sprintf(format, a...)) }
