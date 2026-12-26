package mcp

import (
	"bufio"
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

	"pcldaemon/internal/daemon"
	"pcldaemon/internal/javaenv"
)

// maxLogLines 每实例控制台环形日志上限（与 .NET 版一致）。
const maxLogLines = 2000

// Proc 一个运行中的服务器进程。
type Proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	exited chan struct{} // 退出并完成清理后关闭

	playersMu sync.Mutex
	players   []string // 在线玩家（从控制台输出解析）
}

// observe 从一行控制台输出更新在线玩家（进出消息与 list 结果）。
func (p *Proc) observe(line string) {
	p.playersMu.Lock()
	defer p.playersMu.Unlock()
	if updated, ok := daemon.ParsePlayerLine(line, p.players); ok {
		p.players = updated
	}
}

// Players 当前在线玩家列表副本。
func (p *Proc) Players() []string {
	p.playersMu.Lock()
	defer p.playersMu.Unlock()
	out := make([]string, len(p.players))
	copy(out, p.players)
	return out
}

// Players 返回本 MCP 进程启动的实例当前在线玩家；实例未运行时返回 nil。
func (rt *Runtime) Players(id string) []string {
	rt.mu.Lock()
	proc, ok := rt.procs[id]
	rt.mu.Unlock()
	if !ok {
		return nil
	}
	return proc.Players()
}

// Runtime 管理本 MCP 进程启动的服务器进程与控制台日志。
type Runtime struct {
	mu    sync.Mutex
	procs map[string]*Proc
	logs  map[string]*Ring
}

// NewRuntime 创建运行时。
func NewRuntime() *Runtime {
	return &Runtime{procs: map[string]*Proc{}, logs: map[string]*Ring{}}
}

// Ring 固定行数的日志环形缓冲。
type Ring struct {
	lines []string
}

func (r *Ring) Add(line string) {
	r.lines = append(r.lines, line)
	if len(r.lines) > maxLogLines {
		r.lines = r.lines[len(r.lines)-maxLogLines:]
	}
}

func (r *Ring) Last(n int) string {
	if len(r.lines) == 0 {
		return ""
	}
	if n >= len(r.lines) {
		n = len(r.lines)
	}
	return strings.Join(r.lines[len(r.lines)-n:], "\n")
}

func (rt *Runtime) IsRunning(id string) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	_, ok := rt.procs[id]
	return ok
}

func (rt *Runtime) Pid(id string) int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if p, ok := rt.procs[id]; ok {
		return p.cmd.Process.Pid
	}
	return 0
}

// Start 启动实例进程（须先通过 EULA 检查）。
func (rt *Runtime) Start(row map[string]any) error {
	id := GetStr(row, "Id")
	dir := GetStr(row, "Directory")
	if dir == "" {
		return errors.New("实例未配置目录")
	}

	rt.mu.Lock()
	if _, ok := rt.procs[id]; ok {
		rt.mu.Unlock()
		return fmt.Errorf("「%s」已在运行 (PID %d)", GetStr(row, "Name"), rt.Pid(id))
	}
	rt.mu.Unlock()

	java := GetStr(row, "JavaPath")
	if java == "" || java == "auto" {
		// 自动模式：按实例 MC 版本挑一个检测到的 Java，一个都没匹配上再退回 PATH 里的 java
		java = "java"
		if inst := javaenv.PickFor(GetStr(row, "McVersion"), javaenv.Detect(context.Background(), false)); inst != nil {
			java = inst.Path
		}
	}
	if _, err := exec.LookPath(java); err != nil {
		return fmt.Errorf("找不到 Java 可执行文件 %q: %w", java, err)
	}

	args := []string{
		fmt.Sprintf("-Xmx%dM", GetInt(row, "MaxMemory", 2048)),
		fmt.Sprintf("-Xms%dM", GetInt(row, "MinMemory", 512)),
	}
	args = append(args, strings.Fields(GetStr(row, "JvmArgs"))...)

	// Forge / NeoForge（1.17+）没有 server.jar：通过安装器生成的 @libraries/.../win_args.txt 启动，
	// 其余类型通过 -jar server.jar 启动（与守护进程 Manager.Start 的 startArgs 保持一致）。
	launchArgs := strings.TrimSpace(GetStr(row, "LaunchArgs"))
	typ := strings.ToLower(strings.TrimSpace(GetStr(row, "Type")))
	if launchArgs == "" && (typ == "forge" || typ == "neoforge") {
		launchArgs = daemon.FindLaunchArgs(dir)
	}
	if launchArgs != "" {
		argPath := launchArgs
		if filepath.IsAbs(argPath) {
			if rel, rerr := filepath.Rel(dir, argPath); rerr == nil {
				argPath = rel
			}
		}
		if _, err := os.Stat(filepath.Join(dir, argPath)); err != nil {
			return fmt.Errorf("找不到启动参数文件 %s: %w", launchArgs, err)
		}
		args = append(args, "@"+filepath.ToSlash(argPath), "nogui")
	} else {
		jar := filepath.Join(dir, "server.jar")
		if _, err := os.Stat(jar); err != nil {
			return fmt.Errorf("找不到服务端 jar %s（服务端可能尚未下载完成）: %w", jar, err)
		}
		args = append(args, "-jar", "server.jar", "nogui")
	}

	cmd := exec.Command(java, args...)
	cmd.Dir = dir
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = pw.Close()
		return fmt.Errorf("创建输入管道失败: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		return fmt.Errorf("启动失败: %w", err)
	}

	proc := &Proc{cmd: cmd, stdin: stdin, exited: make(chan struct{})}
	ring := &Ring{}
	ring.Add(fmt.Sprintf("[%s] 启动: %s %s", nowShort(), java, strings.Join(args, " ")))

	rt.mu.Lock()
	rt.procs[id] = proc
	rt.logs[id] = ring
	rt.mu.Unlock()

	go rt.pump(proc, pr, ring)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		if err != nil {
			ring.Add(fmt.Sprintf("[%s] [ERR] 进程异常退出: %v", nowShort(), err))
		}
		rt.mu.Lock()
		delete(rt.procs, id)
		rt.mu.Unlock()
		close(proc.exited)
		ring.Add(fmt.Sprintf("[%s] 进程已退出", nowShort()))
	}()
	return nil
}

// Stop 优雅停止：stdin 发 stop → 等待保存 → 超时强杀。
func (rt *Runtime) Stop(id string, graceful time.Duration) error {
	rt.mu.Lock()
	proc, ok := rt.procs[id]
	ring := rt.logs[id]
	rt.mu.Unlock()
	if !ok {
		return errors.New("该实例未由本 MCP 进程运行（已停止，或由桌面端/Web 启动）")
	}
	if ring != nil {
		ring.Add(fmt.Sprintf("[%s] 收到停止请求，发送 stop 命令…", nowShort()))
	}
	_, _ = io.WriteString(proc.stdin, "stop\n")

	select {
	case <-proc.exited:
		return nil
	case <-time.After(graceful):
	}
	if ring != nil {
		ring.Add(fmt.Sprintf("[%s] %v 内未退出，强制结束", nowShort(), graceful))
	}
	if err := killProcTree(proc.cmd.Process); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("强制结束失败: %w", err)
	}
	select {
	case <-proc.exited:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("进程未响应强制结束")
	}
}

// SendCommand 向运行中的实例发送控制台命令。
func (rt *Runtime) SendCommand(id, line string) error {
	rt.mu.Lock()
	proc, ok := rt.procs[id]
	rt.mu.Unlock()
	if !ok {
		return errors.New("该实例未由本 MCP 进程运行，无法发送指令")
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return errors.New("命令为空")
	}
	_, err := io.WriteString(proc.stdin, line+"\n")
	return err
}

// ReadLog 读取实例控制台最近 n 行。
func (rt *Runtime) ReadLog(id string, n int) string {
	rt.mu.Lock()
	ring := rt.logs[id]
	_, running := rt.procs[id]
	rt.mu.Unlock()
	if ring == nil || len(ring.lines) == 0 {
		if running {
			return "暂无日志输出。"
		}
		return "本进程没有该实例的控制台日志（可能未运行，或由其他进程启动）。"
	}
	return ring.Last(n)
}

func (rt *Runtime) pump(proc *Proc, r io.Reader, ring *Ring) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		// MC 日志自带 [HH:mm:ss] 前缀时不重复加
		if tsRe.MatchString(line) {
			ring.Add(line)
		} else {
			ring.Add(fmt.Sprintf("[%s] %s", nowShort(), line))
		}
		proc.observe(line)
	}
}

// tsRe 匹配日志行自带的 [HH:mm:ss] 时间戳前缀。
var tsRe = regexp.MustCompile(`^\[\d{2}:\d{2}:\d{2}\]`)

func nowShort() string { return time.Now().Format("15:04:05") }

// EulaAgreed 检查实例目录下 eula.txt 是否已同意。
func EulaAgreed(row map[string]any) bool {
	return EulaState(row) == "true"
}

// eulaState 返回 "true"（已同意）/"false"（文件存在但未同意）/"absent"（文件不存在）。
func EulaState(row map[string]any) string {
	b, err := os.ReadFile(filepath.Join(GetStr(row, "Directory"), "eula.txt"))
	if err != nil {
		return "absent"
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "eula=true") {
			return "true"
		}
	}
	return "false"
}

// WriteEula 向实例目录追加 eula=true。
func WriteEula(row map[string]any) error {
	f, err := os.OpenFile(filepath.Join(GetStr(row, "Directory"), "eula.txt"),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString("\neula=true\n")
	return err
}

// Describe 实例概览文本。
func Describe(rt *Runtime, row map[string]any) string {
	id := GetStr(row, "Id")
	status := "已停止"
	extra := ""
	if rt.IsRunning(id) {
		pid := rt.Pid(id)
		status = fmt.Sprintf("运行中 (PID %d)", pid)
		if st := daemon.ProcessStatsFor(pid); st != nil {
			extra += fmt.Sprintf("\n资源: CPU %.1f%% · 内存 %.0f MiB（虚拟 %.0f MiB）",
				st.CPUPercent, float64(st.RSSBytes)/1048576, float64(st.VMSBytes)/1048576)
		}
		players := rt.Players(id)
		if len(players) > 0 {
			extra += fmt.Sprintf("\n在线玩家: %d 人（%s）", len(players), strings.Join(players, ", "))
		} else {
			extra += "\n在线玩家: 0 人（可在控制台发送 list 刷新）"
		}
	}
	return fmt.Sprintf("名称: %s\nID: %s\n类型: %s\nMC 版本: %s (构建: %s)\n目录: %s\n内存: %d–%d MiB\nJava: %s\nJVM: %s\n状态: %s%s",
		GetStr(row, "Name"), id, GetStr(row, "Type"), GetStr(row, "McVersion"),
		GetStr(row, "Build", "latest"), GetStr(row, "Directory"),
		GetInt(row, "MinMemory", 512), GetInt(row, "MaxMemory", 2048),
		GetStr(row, "JavaPath", "auto"), GetStr(row, "JvmArgs"), status, extra)
}

// LogLinef 向实例控制台日志写一条消息（供上层留痕）。
func (rt *Runtime) LogLinef(id, format string, a ...any) {
	rt.mu.Lock()
	ring := rt.logs[id]
	rt.mu.Unlock()
	if ring != nil {
		ring.Add(fmt.Sprintf("[%s] %s", nowShort(), fmt.Sprintf(format, a...)))
	}
}

// killProcTree 强制结束进程树（与守护进程 Manager.Stop 的 killTree 一致）：
// Windows 用 taskkill /F /T 连带子进程结束，其它平台直接 Kill。
func killProcTree(p *os.Process) error {
	if runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(p.Pid)).Run()
		return nil
	}
	return p.Kill()
}
