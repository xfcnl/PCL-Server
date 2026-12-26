package daemon

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pcldaemon/internal/javaenv"
	"pcldaemon/internal/registry"
	stypes "pcldaemon/internal/servertypes"
)

func logf(format string, a ...any) { log.Printf(format, a...) }

// Hub 实例集合：注册表 + 各实例 Manager + 版本清单缓存 + 全局下载状态。
type Hub struct {
	reg   *registry.Store
	mu    sync.Mutex
	insts map[string]*Manager // key: 实例 ID

	mfMu       sync.Mutex
	manifest   *mcManifest
	manifestAt time.Time

	dlMu   sync.Mutex
	dlBusy bool
	dlText string

	// Java 自动下载任务（与上面共用 dlMu 保护）
	javaBusy bool
	javaText string
}

// NewHub 创建 Hub。
func NewHub(reg *registry.Store) *Hub {
	return &Hub{reg: reg, insts: make(map[string]*Manager)}
}

// Registry 暴露注册表（只读用途）。
func (h *Hub) Registry() *registry.Store { return h.reg }

// rowToConfig 把注册表行转成实例配置。
func rowToConfig(row map[string]any) Config {
	return Config{
		Name:       registry.GetStr(row, "Name"),
		Type:       registry.GetStr(row, "Type"),
		McVersion:  registry.GetStr(row, "McVersion"),
		LaunchArgs: registry.GetStr(row, "LaunchArgs"),
		JavaPath:   registry.GetStr(row, "JavaPath", "auto"),
		ServerDir:  registry.GetStr(row, "Directory"),
		Jar:        "server.jar",
		JvmArgs:    registry.GetStr(row, "JvmArgs"),
		MaxRamMB:   registry.GetInt(row, "MaxMemory", 2048),
		MinRamMB:   registry.GetInt(row, "MinMemory", 512),
	}
}

// managerFor 取（或创建）实例的 Manager。
func (h *Hub) managerFor(row map[string]any) *Manager {
	id := registry.GetStr(row, "Id")
	h.mu.Lock()
	defer h.mu.Unlock()
	if m, ok := h.insts[id]; ok {
		return m
	}
	m := NewManager(rowToConfig(row))
	h.insts[id] = m
	return m
}

// Find 按 ID 或名称（不区分大小写）查实例，返回注册表行。
func (h *Hub) Find(idOrName string) (map[string]any, error) {
	return h.reg.Find(idOrName)
}

// InstanceInfo 给前端的实例概要。
type InstanceInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Version   string `json:"version"`
	Status    string `json:"status"`
	Pid       int    `json:"pid"`
	Directory string `json:"directory"`
	Jar       string `json:"jar"`
	JavaPath  string `json:"javaPath"`
	JvmArgs   string `json:"jvmArgs"`
	MaxRamMB  int    `json:"maxRamMb"`
	MinRamMB  int    `json:"minRamMb"`
}

// List 列出全部实例（含运行状态）。
func (h *Hub) List() ([]InstanceInfo, error) {
	rows, err := h.reg.List()
	if err != nil {
		return nil, err
	}
	registry.SortRows(rows)
	out := make([]InstanceInfo, 0, len(rows))
	for _, row := range rows {
		m := h.managerFor(row)
		out = append(out, InstanceInfo{
			ID:        registry.GetStr(row, "Id"),
			Name:      registry.GetStr(row, "Name"),
			Type:      registry.GetStr(row, "Type"),
			Version:   registry.GetStr(row, "McVersion"),
			Status:    string(m.Status()),
			Pid:       m.Pid(),
			Directory: registry.GetStr(row, "Directory"),
			Jar:       registry.GetStr(row, "Jar", "server.jar"),
			JavaPath:  registry.GetStr(row, "JavaPath", "auto"),
			JvmArgs:   registry.GetStr(row, "JvmArgs"),
			MaxRamMB:  registry.GetInt(row, "MaxMemory", 2048),
			MinRamMB:  registry.GetInt(row, "MinMemory", 512),
		})
	}
	return out, nil
}

// UpdateSettings 更新实例的显示名/内存/JVM/Java 路径（写注册表，重启生效）。
func (h *Hub) UpdateSettings(idOrName string, maxMem, minMem int, jvmArgs, javaPath, newName string) (string, error) {
	rows, err := h.reg.List()
	if err != nil {
		return "", err
	}
	row, err := h.reg.Find(idOrName)
	if err != nil || row == nil {
		return "", fmt.Errorf("找不到实例「%s」", idOrName)
	}
	max := maxMem
	if max <= 0 {
		max = registry.GetInt(row, "MaxMemory", 2048)
	}
	min := minMem
	if min <= 0 {
		min = registry.GetInt(row, "MinMemory", 512)
	}
	if min < 256 || max < min || max > 65536 {
		return "", fmt.Errorf("内存参数无效：min=%d, max=%d（要求 256 ≤ min ≤ max ≤ 65536）", min, max)
	}
	if newName != "" && strings.ContainsAny(newName, `\/:*?"<>|`) {
		return "", errors.New("新名称含非法字符")
	}
	if newName != "" {
		registry.SetStr(row, "Name", strings.TrimSpace(newName))
	}
	if jvmArgs != "" {
		registry.SetStr(row, "JvmArgs", jvmArgs)
	}
	if javaPath != "" {
		registry.SetStr(row, "JavaPath", javaPath)
	}
	registry.SetInt(row, "MaxMemory", max)
	registry.SetInt(row, "MinMemory", min)
	for i, r := range rows {
		if strings.EqualFold(registry.GetStr(r, "Id"), registry.GetStr(row, "Id")) {
			rows[i] = row
		}
	}
	if err := h.reg.Save(rows); err != nil {
		return "", err
	}
	// 停止状态下让内存中的 Manager 同步新配置
	if m := h.managerFor(row); m.Status() == StatusStopped {
		m.SetConfig(rowToConfig(row))
	}
	return registry.GetStr(row, "Name"), nil
}

// Remove 删除注册记录（保留目录与存档）。
func (h *Hub) Remove(idOrName string) error {
	row, err := h.reg.Find(idOrName)
	if err != nil || row == nil {
		return fmt.Errorf("找不到实例「%s」", idOrName)
	}
	id := registry.GetStr(row, "Id")
	if m := h.managerFor(row); m.Status() != StatusStopped {
		return errors.New("实例正在运行，请先停止")
	}
	h.mu.Lock()
	delete(h.insts, id)
	h.mu.Unlock()
	return h.reg.Remove(id)
}

// CreateInstance 注册一个新实例（下载完成后调用）。
func (h *Hub) CreateInstance(name, typ, mcVersion, dir string) error {
	rows, err := h.reg.List()
	if err != nil {
		return err
	}
	// 防重名
	for _, r := range rows {
		if strings.EqualFold(registry.GetStr(r, "Name"), name) {
			return fmt.Errorf("已有同名实例「%s」", name)
		}
	}
	row := map[string]any{}
	registry.SetStr(row, "Name", name)
	registry.SetStr(row, "Type", typ)
	registry.SetStr(row, "McVersion", mcVersion)
	registry.SetStr(row, "Build", "latest")
	registry.SetInt(row, "MaxMemory", autoMaxMem())
	registry.SetInt(row, "MinMemory", 512)
	registry.SetStr(row, "JvmArgs", "-XX:+UseG1GC")
	registry.SetStr(row, "JavaPath", "auto")
	registry.SetStr(row, "Directory", dir)
	row["Properties"] = defaultProperties()
	row["Network"] = map[string]any{"Port": float64(25565), "QueryPort": float64(25565), "RconPort": float64(25575), "BindAddress": "0.0.0.0"}
	row["Backup"] = map[string]any{"Enabled": false, "CronExpression": "0 3 * * *", "RetentionDays": float64(7), "Paths": nil}
	row["Mods"] = map[string]any{"Plugins": nil, "Mods": nil}
	// ID 由 Save 前按目录生成（与 .NET 逻辑一致）
	if err := ensureRowID(row); err != nil {
		return err
	}
	rows = append(rows, row)
	return h.reg.Save(rows)
}

// ensureRowID 按目录路径生成稳定 ID（SHA256 前 32 hex，Windows 大写）。
func ensureRowID(row map[string]any) error {
	if registry.GetStr(row, "Id") != "" {
		return nil
	}
	dir := registry.GetStr(row, "Directory")
	if dir == "" {
		return errors.New("实例缺少目录")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	key := filepath.Clean(abs)
	if filepath.Separator == '\\' {
		key = strings.ToUpper(key)
	}
	sum := sha256.Sum256([]byte(key))
	registry.SetStr(row, "Id", hex.EncodeToString(sum[:])[:32])
	return nil
}

// defaultProperties 与 .NET ServerInstanceConfig 默认值对齐。
func defaultProperties() map[string]any {
	return map[string]any{
		"ServerIp": "", "ServerPort": float64(25565), "Motd": "A Minecraft Server",
		"MaxPlayers": float64(20), "OnlineMode": true, "AllowFlight": false,
		"LevelName": "world", "Gamemode": "survival", "Difficulty": "normal",
		"Hardcore": false, "Pvp": true, "SpawnAnimals": true, "SpawnMonsters": true,
		"SpawnNpcs": true, "ViewDistance": float64(10), "SimulationDistance": float64(10),
		"EnableCommandBlock": false, "EnableRcon": false, "RconPassword": "",
		"RconPort": float64(25575), "ForceGamemode": false, "EnableQuery": false,
		"QueryPort": float64(25565), "Extra": nil,
	}
}

// DefaultServersRoot 默认实例安装根目录。
func DefaultServersRoot() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "PCL.Server", "servers")
	}
	return "servers"
}

// resolveInstallDir 决定新实例的安装目录：
// dir 为空 → 默认根目录下的 <实例名>；非空 → 必须是绝对路径（由用户指定）。
func resolveInstallDir(dir, name string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return filepath.Join(DefaultServersRoot(), sanitizeName(name)), nil
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("安装目录必须是绝对路径（例如 D:\\servers\\my-server），收到: %s", dir)
	}
	return filepath.Clean(dir), nil
}

// ---------- 版本清单与下载（多实例共用，全局单下载任务） ----------

// 版本清单源：官方 piston-meta 优先，失败回退 BMCLAPI 国内镜像。
var manifestURLs = []string{
	"https://piston-meta.mojang.com/mc/game/version_manifest_v2.json",
	"https://bmclapi2.bangbang93.com/mc/game/version_manifest_v2.json",
}

// VersionItem 一个可下载的 Minecraft 版本。
type VersionItem struct {
	Version string `json:"version"`
	Badge   string `json:"badge,omitempty"`
}

// VersionGroup 一组版本（正式版 / 快照版 / 远古版）。
type VersionGroup struct {
	Title string        `json:"title"`
	Items []VersionItem `json:"items"`
}

type mcManifest struct {
	Latest struct {
		Release string `json:"release"`
	} `json:"latest"`
	Versions []struct {
		ID   string `json:"id"`
		Type string `json:"type"` // release / snapshot / old_beta / old_alpha
		URL  string `json:"url"`
	} `json:"versions"`
}

var httpClient = &http.Client{Timeout: 20 * time.Second}

// fetchManifest 拉取版本清单，按顺序尝试各镜像。
func fetchManifest(ctx context.Context) (*mcManifest, error) {
	var lastErr error
	for _, u := range manifestURLs {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "pcldaemon/0.2")
		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
			continue
		}
		var mf mcManifest
		if err := json.Unmarshal(body, &mf); err != nil {
			lastErr = err
			continue
		}
		return &mf, nil
	}
	return nil, fmt.Errorf("所有版本源都不可用: %v", lastErr)
}

// VersionGroups 返回分组后的版本列表，带 10 分钟内存缓存。
func (h *Hub) VersionGroups(ctx context.Context) ([]VersionGroup, error) {
	h.mfMu.Lock()
	if h.manifest != nil && time.Since(h.manifestAt) < 10*time.Minute {
		mf := h.manifest
		h.mfMu.Unlock()
		return groupManifest(mf), nil
	}
	h.mfMu.Unlock()

	mf, err := fetchManifest(ctx)
	if err != nil {
		return nil, err
	}
	h.mfMu.Lock()
	h.manifest = mf
	h.manifestAt = time.Now()
	h.mfMu.Unlock()
	return groupManifest(mf), nil
}

func groupManifest(mf *mcManifest) []VersionGroup {
	var releases, snapshots, olds []VersionItem
	for _, v := range mf.Versions {
		switch v.Type {
		case "release":
			it := VersionItem{Version: v.ID}
			if v.ID == mf.Latest.Release {
				it.Badge = "最新"
			}
			releases = append(releases, it)
		case "snapshot":
			if len(snapshots) < 15 {
				snapshots = append(snapshots, VersionItem{Version: v.ID})
			}
		default: // old_beta / old_alpha
			if len(olds) < 10 {
				olds = append(olds, VersionItem{Version: v.ID})
			}
		}
	}
	groups := []VersionGroup{{Title: "正式版", Items: releases}}
	if len(snapshots) > 0 {
		groups = append(groups, VersionGroup{Title: "快照版", Items: snapshots})
	}
	if len(olds) > 0 {
		groups = append(groups, VersionGroup{Title: "远古版", Items: olds})
	}
	return groups
}

// VanillaVersionList 返回全部版本 ID（按清单顺序）与最新正式版。
func VanillaVersionList(ctx context.Context) (all []string, latest string, err error) {
	mf, err := fetchManifest(ctx)
	if err != nil {
		return nil, "", err
	}
	all = make([]string, 0, len(mf.Versions))
	for _, v := range mf.Versions {
		all = append(all, v.ID)
	}
	return all, mf.Latest.Release, nil
}

// VanillaDownloadInfo 返回指定版本 server.jar 的下载地址与 SHA1（官方源+镜像回退）。
func VanillaDownloadInfo(ctx context.Context, version string) (url, sha1 string, err error) {
	mf, err := fetchManifest(ctx)
	if err != nil {
		return "", "", err
	}
	var vurl string
	for _, v := range mf.Versions {
		if v.ID == version {
			vurl = v.URL
			break
		}
	}
	if vurl == "" {
		return "", "", fmt.Errorf("清单里找不到版本 %s", version)
	}
	return resolveServerJarURL(ctx, vurl)
}

// DownloadStatus 当前下载任务状态。
func (h *Hub) DownloadStatus() (busy bool, text string) {
	h.dlMu.Lock()
	defer h.dlMu.Unlock()
	return h.dlBusy, h.dlText
}

// setDownloadText 仅更新下载进度文案。
func (h *Hub) setDownloadText(text string) {
	h.dlMu.Lock()
	h.dlText = text
	h.dlMu.Unlock()
}

// BeginDownload 原子地认领下载任务（全局同时只允许一个）。
func (h *Hub) BeginDownload() error {
	h.dlMu.Lock()
	defer h.dlMu.Unlock()
	if h.dlBusy {
		return errors.New("已有下载任务进行中")
	}
	h.dlBusy = true
	h.dlText = "正在获取版本信息…"
	return nil
}

// EndDownload 释放下载任务标志。
func (h *Hub) EndDownload() {
	h.dlMu.Lock()
	h.dlBusy = false
	h.dlText = ""
	h.dlMu.Unlock()
}

// DownloadVanilla 下载 Vanilla（兼容旧调用方），见 DownloadTyped。
func (h *Hub) DownloadVanilla(ctx context.Context, version, name, dir string, agreeEula, autoStart bool) {
	h.EndDownload()
	defer h.EndDownload()
	if err := h.BeginDownload(); err != nil {
		logf("[下载失败] %v", err)
		return
	}
	h.downloadVanillaInner(ctx, version, name, dir, agreeEula, autoStart)
}

// downloadVanillaInner Vanilla 下载主体（调用方已持锁）。
// dir 为空时安装到默认根目录下的 <实例名>，非空时必须是绝对路径。
func (h *Hub) downloadVanillaInner(ctx context.Context, version, name, dir string, agreeEula, autoStart bool) {
	fail := func(format string, a ...any) {
		logf("[下载失败] "+format, a...)
	}

	h.LogAll("[下载] 获取版本清单…")
	mf, err := fetchManifest(ctx)
	if err != nil {
		fail("%v", err)
		return
	}
	var vurl string
	for _, v := range mf.Versions {
		if v.ID == version {
			vurl = v.URL
			break
		}
	}
	if vurl == "" {
		fail("清单里找不到版本 %s", version)
		return
	}

	h.setDownloadText("正在解析服务端下载地址…")
	serverURL, sha1Hex, err := resolveServerJarURL(ctx, vurl)
	if err != nil {
		fail("%v", err)
		return
	}

	if name == "" {
		name = version
	}
	instDir, err := resolveInstallDir(dir, name)
	if err != nil {
		fail("%v", err)
		return
	}
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		fail("创建目录失败: %v", err)
		return
	}
	jarPath := filepath.Join(instDir, "server.jar")

	h.LogAll(fmt.Sprintf("[下载] %s → %s", serverURL, jarPath))
	if err := downloadFile(ctx, jarPath, serverURL, sha1Hex, func(pct int) {
		h.setDownloadText(fmt.Sprintf("正在下载 server.jar … %d%%", pct))
	}); err != nil {
		fail("%v", err)
		return
	}

	// EULA：必须由用户在前端勾选同意后才写入，绝不代签。
	if agreeEula {
		if err := os.WriteFile(filepath.Join(instDir, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
			h.LogAll(fmt.Sprintf("[提示] eula.txt 写入失败: %v（首次启动前需手动同意 EULA）", err))
		} else {
			h.LogAll("[下载] 已写入 eula.txt（用户已在前端同意 Minecraft EULA）")
		}
	}

	if err := h.CreateInstance(sanitizeName(name), "Vanilla", version, instDir); err != nil {
		fail("注册实例失败: %v", err)
		return
	}
	h.LogAll(fmt.Sprintf("[下载完成] %s 已就绪，已注册为新实例", name))

	if autoStart {
		h.LogAll("[下载] 自动启动服务器…")
		if row, _ := h.Find(name); row != nil {
			if err := h.managerFor(row).Start(context.Background(), agreeEula); err != nil {
				h.LogAll(fmt.Sprintf("[启动失败] %v", err))
			}
		}
	}
}

// DownloadTyped 下载指定类型服务端并注册为新实例。
// 调用方需先 BeginDownload 认领任务，结束后 EndDownload。
// dir 为空时安装到默认根目录下的 <实例名>，非空时必须是绝对路径。
func (h *Hub) DownloadTyped(ctx context.Context, stype, version, name, build, dir string, agreeEula, autoStart bool) {
	defer h.EndDownload()

	if strings.EqualFold(stype, "Vanilla") {
		h.downloadVanillaInner(ctx, version, name, dir, agreeEula, autoStart)
		return
	}

	fail := func(format string, a ...any) { logf("[下载失败] "+format, a...) }
	dl, err := stypes.Resolve(ctx, stype, version, build)
	if err != nil {
		fail("%v", err)
		return
	}
	// Forge / NeoForge：下载的是安装器（installer jar），需要 Java 跑 --installServer 才能得到启动文件
	if dl.Installer || IsInstallerType(stype) {
		h.downloadInstallerInner(ctx, stype, version, name, build, dl, dir, agreeEula, autoStart)
		return
	}
	if name == "" {
		name = version
	}
	dirName := sanitizeName(name)
	instDir, err := resolveInstallDir(dir, name)
	if err != nil {
		fail("%v", err)
		return
	}
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		fail("创建目录失败: %v", err)
		return
	}
	jarPath := filepath.Join(instDir, "server.jar")
	h.LogAll(fmt.Sprintf("[下载] %s → %s", dl.URL, jarPath))
	if err := downloadTyped(ctx, jarPath, dl, func(pct int) {
		h.setDownloadText(fmt.Sprintf("正在下载 server.jar … %d%%", pct))
	}); err != nil {
		fail("%v", err)
		return
	}
	if agreeEula {
		if err := os.WriteFile(filepath.Join(instDir, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
			h.LogAll(fmt.Sprintf("[提示] eula.txt 写入失败: %v", err))
		} else {
			h.LogAll("[下载] 已写入 eula.txt（用户已在前端同意 Minecraft EULA）")
		}
	}
	if err := h.CreateInstance(dirName, stype, version, instDir); err != nil {
		fail("注册实例失败: %v", err)
		return
	}
	h.LogAll(fmt.Sprintf("[下载完成] %s（%s %s）已就绪，已注册为新实例", name, stype, version))
	if autoStart {
		h.LogAll("[下载] 自动启动服务器…")
		if row, _ := h.Find(dirName); row != nil {
			if err := h.managerFor(row).Start(context.Background(), agreeEula); err != nil {
				h.LogAll(fmt.Sprintf("[启动失败] %v", err))
			}
		}
	}
}

// downloadInstallerInner Forge / NeoForge 安装器流程：
// 选择与 MC 版本匹配的 Java → 下载安装器 → 运行 --installServer → 找到启动参数文件 → 注册实例。
func (h *Hub) downloadInstallerInner(ctx context.Context, stype, version, name, build string, dl stypes.Download, dir string, agreeEula, autoStart bool) {
	typ := CanonicalServerType(stype)
	fail := func(format string, a ...any) { logf("[下载失败] "+format, a...) }

	if name == "" {
		name = version
	}
	dirName := sanitizeName(name)
	instDir, err := resolveInstallDir(dir, name)
	if err != nil {
		fail("%v", err)
		return
	}
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		fail("创建目录失败: %v", err)
		return
	}

	// 1) 选择 Java：安装器本身要用 Java 跑，版本还要与 MC 匹配，找不到就提前给出明确提示
	required := javaenv.RequiredMajor(version)
	java := pickJavaFor(ctx, version)
	if java == nil {
		if required > 0 {
			fail("未找到可用的 Java %d（%s %s 的安装器需要它）。请先安装 Java %d，或在「版本设置 → Java 环境」/ MCP install_java 中一键下载", required, typ, version, required)
		} else {
			fail("未检测到可用的 Java。请先安装 Java，或在「版本设置 → Java 环境」/ MCP install_java 中下载")
		}
		return
	}
	h.LogAll(fmt.Sprintf("[安装] 使用 Java %s（%s %d）运行 %s 安装器", java.Version, java.Vendor, java.Major, typ))

	// 2) 下载安装器到实例目录（结束后删除）
	installer := filepath.Join(instDir, ".pcl-installer.jar")
	h.LogAll(fmt.Sprintf("[下载] %s 安装器 %s → %s", typ, dl.URL, installer))
	if err := downloadTyped(ctx, installer, dl, func(pct int) {
		h.setDownloadText(fmt.Sprintf("正在下载 %s 安装器 … %d%%", typ, pct))
	}); err != nil {
		_ = os.Remove(installer)
		fail("%v", err)
		return
	}

	// 3) 运行安装器（它会自己下载依赖库，可能耗时数分钟），输出逐行写入日志流
	h.setDownloadText(fmt.Sprintf("正在运行 %s 安装器（下载依赖库，请稍候）…", typ))
	h.LogAll(fmt.Sprintf("[安装] java -jar installer.jar --installServer（工作目录 %s；首次会下载依赖库，可能耗时数分钟）", instDir))
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	err = RunServerInstaller(runCtx, java.Path, installer, instDir, func(line string) {
		h.LogAll("[安装器] " + line)
	})
	cancel()
	_ = os.Remove(installer)
	if err != nil {
		fail("%s 安装器执行失败: %v", typ, err)
		return
	}

	// 4) 1.17+ 的 Forge / NeoForge 没有可直接 -jar 的服务端，必须找到启动参数文件
	launchArgs := FindLaunchArgs(instDir)
	if launchArgs == "" {
		fail("安装器已结束，但没有找到启动参数文件（libraries/.../%s）。较老的 %s 版本（≤1.16.5）不使用该流程，暂不支持", LaunchArgsFileName(), typ)
		return
	}
	h.LogAll(fmt.Sprintf("[安装] 已生成启动参数文件：%s", launchArgs))

	// 5) EULA 与实例注册
	if agreeEula {
		if err := os.WriteFile(filepath.Join(instDir, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
			h.LogAll(fmt.Sprintf("[提示] eula.txt 写入失败: %v", err))
		} else {
			h.LogAll("[下载] 已写入 eula.txt（用户已在前端同意 Minecraft EULA）")
		}
	}
	if err := h.CreateInstance(dirName, typ, version, instDir); err != nil {
		fail("注册实例失败: %v", err)
		return
	}
	if err := h.setInstanceField(dirName, "LaunchArgs", launchArgs); err != nil {
		h.LogAll(fmt.Sprintf("[提示] 记录启动参数文件失败（启动时会自动重新定位）: %v", err))
	}
	if b := strings.TrimSpace(build); b != "" && !strings.EqualFold(b, "latest") && !strings.EqualFold(b, "recommended") {
		if err := h.setInstanceField(dirName, "Build", b); err != nil {
			_ = err
		}
	}
	h.LogAll(fmt.Sprintf("[下载完成] %s（%s %s）已就绪，已注册为新实例", name, typ, version))
	if autoStart {
		h.LogAll("[下载] 自动启动服务器…")
		if row, _ := h.Find(dirName); row != nil {
			if err := h.managerFor(row).Start(context.Background(), agreeEula); err != nil {
				h.LogAll(fmt.Sprintf("[启动失败] %v", err))
			}
		}
	}
}

// setInstanceField 修改注册表里某实例的单个字符串字段。
func (h *Hub) setInstanceField(idOrName, key, value string) error {
	rows, err := h.reg.List()
	if err != nil {
		return err
	}
	for _, r := range rows {
		if strings.EqualFold(registry.GetStr(r, "Name"), idOrName) || strings.EqualFold(registry.GetStr(r, "Id"), idOrName) {
			registry.SetStr(r, key, value)
			return h.reg.Save(rows)
		}
	}
	return fmt.Errorf("找不到实例「%s」", idOrName)
}

// downloadTyped 按类型元数据校验并落盘。
func downloadTyped(ctx context.Context, dst string, dl stypes.Download, onProgress func(int)) error {
	if dl.SHA256 != "" {
		return downloadSHA(dst, dl.URL, dl.SHA256, sha256.New, onProgress)
	}
	if dl.SHA1 != "" {
		return downloadSHA(dst, dl.URL, dl.SHA1, sha1Of, onProgress)
	}
	return downloadSHA(dst, dl.URL, "", sha256.New, onProgress)
}

// LogAll 向所有实例日志流广播（下载进度等多实例共享消息）。
func (h *Hub) LogAll(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.insts {
		m.LogLinef("%s", msg)
	}
	logf("%s", msg)
}

// resolveServerJarURL 从版本 JSON 里取 server.jar 下载地址与 SHA1，带镜像回退。
func resolveServerJarURL(ctx context.Context, versionJSONURL string) (url, sha1Hex string, err error) {
	urls := []string{versionJSONURL}
	if i := strings.Index(versionJSONURL, "piston-data.mojang.com"); i >= 0 {
		urls = append(urls, strings.Replace(versionJSONURL, "piston-data.mojang.com", "bmclapi2.bangbang93.com", 1))
	}
	var lastErr error
	for _, u := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "pcldaemon/0.2")
		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
			continue
		}
		var vj struct {
			Downloads struct {
				Server struct {
					URL  string `json:"url"`
					Sha1 string `json:"sha1"`
				} `json:"server"`
			} `json:"downloads"`
		}
		if err := json.Unmarshal(body, &vj); err != nil {
			lastErr = err
			continue
		}
		if vj.Downloads.Server.URL == "" {
			lastErr = fmt.Errorf("该版本没有服务端下载项")
			continue
		}
		return vj.Downloads.Server.URL, vj.Downloads.Server.Sha1, nil
	}
	return "", "", lastErr
}

// downloadFile 流式下载到本地，边下边算 SHA1；expectedSHA1 非空时校验完整性。
func downloadFile(ctx context.Context, dst, url, expectedSHA1 string, onProgress func(pct int)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.2")
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	// 临时文件 + Rename 原子写，下载中断/校验失败不会留下半个 server.jar。
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}()

	// Vanilla server 下载项给的是 SHA-1（Mojang 版本 JSON 的 sha1 字段），
	// 早期这里误用了 sha256.New()，导致校验必然失败。
	hasher := sha1.New()
	total := resp.ContentLength
	var got int64
	lastPct := -1
	buf := make([]byte, 64*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			_, _ = hasher.Write(buf[:n])
			got += int64(n)
			if total > 0 {
				pct := int(got * 100 / total)
				if pct != lastPct && pct%5 == 0 {
					lastPct = pct
					onProgress(pct)
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	if expectedSHA1 != "" {
		actual := hex.EncodeToString(hasher.Sum(nil))
		if actual != strings.ToLower(expectedSHA1) {
			return fmt.Errorf("SHA1 校验失败（期望 %s，实际 %s），已删除损坏文件", expectedSHA1, actual)
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	onProgress(100)
	return nil
}

var nameReplacer = strings.NewReplacer("\\", "_", "/", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")

// sanitizeName 把实例名转成安全的目录名。
func sanitizeName(s string) string {
	s = nameReplacer.Replace(strings.TrimSpace(s))
	if s == "" {
		return "server"
	}
	return s
}

// autoMaxMem 按物理内存的 1/4 自动配置上限（夹在 [1024, 16384]）。
func autoMaxMem() int {
	total := TotalMemoryMB()
	max := int(total / 4)
	if max < 1024 {
		max = 1024
	}
	if max > 16384 {
		max = 16384
	}
	return max
}

// ImportConfigJSON 把旧版单实例 config.json 导入注册表（仅当注册表为空）。
// 返回是否发生了导入。
func (h *Hub) ImportConfigJSON(cfgPath string) (bool, error) {
	rows, err := h.reg.List()
	if err != nil {
		return false, err
	}
	if len(rows) > 0 {
		return false, nil
	}
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return false, nil // 没有 config.json 就跳过
	}
	var legacy struct {
		Name      string `json:"name"`
		JavaPath  string `json:"javaPath"`
		ServerDir string `json:"serverDir"`
		Jar       string `json:"jar"`
		JvmArgs   string `json:"jvmArgs"`
		MaxRamMB  int    `json:"maxRamMb"`
		MinRamMB  int    `json:"minRamMb"`
	}
	if err := json.Unmarshal(b, &legacy); err != nil {
		return false, fmt.Errorf("解析旧 config.json 失败: %w", err)
	}
	if legacy.ServerDir == "" {
		return false, nil
	}
	abs, err := filepath.Abs(legacy.ServerDir)
	if err != nil {
		abs = legacy.ServerDir
	}
	name := legacy.Name
	if name == "" {
		name = filepath.Base(abs)
	}
	row := map[string]any{}
	registry.SetStr(row, "Name", name)
	registry.SetStr(row, "Type", "Vanilla")
	registry.SetStr(row, "JavaPath", orStr(legacy.JavaPath, "auto"))
	registry.SetStr(row, "JvmArgs", legacy.JvmArgs)
	registry.SetInt(row, "MaxMemory", orInt(legacy.MaxRamMB, 2048))
	registry.SetInt(row, "MinMemory", orInt(legacy.MinRamMB, 512))
	registry.SetStr(row, "Directory", abs)
	if err := ensureRowID(row); err != nil {
		return false, err
	}
	rows = append(rows, row)
	logf("已从 config.json 导入实例「%s」（%s）", name, abs)
	return true, h.reg.Save(rows)
}

func orStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func orInt(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

// ManagerFor 取（或创建）实例的 Manager（导出供 api 层使用）。
func (h *Hub) ManagerFor(row map[string]any) *Manager { return h.managerFor(row) }

// StopAll 优雅停止所有运行中的实例（守护进程退出时调用）。
func (h *Hub) StopAll() {
	rows, err := h.reg.List()
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, row := range rows {
		m := h.managerFor(row)
		if m.Status() != StatusStopped {
			wg.Add(1)
			go func(m *Manager) { defer wg.Done(); _ = m.Stop() }(m)
		}
	}
	wg.Wait()
}

// downloadSHA 通用下载：按 hasher 校验（期望值为空则跳过校验），进度回调。
func downloadSHA(dst, url, expected string, newHash func() hash.Hash, onProgress func(int)) error {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.3")
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	h := newHash()
	total := resp.ContentLength
	var got int64
	lastPct := -1
	buf := make([]byte, 64*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			_, _ = h.Write(buf[:n])
			got += int64(n)
			if total > 0 {
				pct := int(got * 100 / total)
				if pct != lastPct && pct%5 == 0 {
					lastPct = pct
					onProgress(pct)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if expected != "" {
		actual := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(actual, expected) {
			_ = os.Remove(dst)
			return fmt.Errorf("校验失败（期望 %s，实际 %s），已删除损坏文件", expected, actual)
		}
	}
	onProgress(100)
	return nil
}

func sha1Of() hash.Hash { return sha1.New() }
