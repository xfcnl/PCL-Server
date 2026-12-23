package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 模组源：Modrinth，免费公开 API，无需 key。
// 变量形式便于测试时指向 httptest 服务。
var modrinthAPI = "https://api.modrinth.com"

// 资源类别：模组（Fabric / Forge / NeoForge）与插件（Paper / Purpur / Folia）。
const (
	KindMod    = "mod"
	KindPlugin = "plugin"
)

// KindForType 返回实例类型对应的资源类别与 Modrinth 加载器集合。
// ok=false 表示该类型不支持模组 / 插件管理（如 Vanilla）。
func KindForType(serverType string) (kind string, loaders []string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(serverType)) {
	case "fabric":
		return KindMod, []string{"fabric"}, true
	case "forge":
		return KindMod, []string{"forge"}, true
	case "neoforge":
		return KindMod, []string{"neoforge"}, true
	case "paper":
		return KindPlugin, []string{"paper", "spigot", "bukkit"}, true
	case "purpur":
		return KindPlugin, []string{"purpur", "paper", "spigot", "bukkit"}, true
	case "folia":
		return KindPlugin, []string{"folia"}, true
	default:
		return "", nil, false
	}
}

// Kind 当前实例的资源类别（见 KindForType）。
func (m *Manager) Kind() (kind string, loaders []string, ok bool) {
	return KindForType(m.Config().Type)
}

// MCVersion 当前实例的 Minecraft 版本。
func (m *Manager) MCVersion() string { return m.Config().McVersion }

// ModVersion 一个模组版本的下载项。
// server_side 为 required / optional / unsupported；unsupported 表示该版本不可用于服务端。
type ModVersion struct {
	ID            string   `json:"id"`
	VersionNumber string   `json:"version_number"`
	GameVersions  []string `json:"game_versions"`
	Loaders       []string `json:"loaders,omitempty"`
	ServerSide    string   `json:"server_side,omitempty"`
	ClientSide    string   `json:"client_side,omitempty"`
	Environment   []string `json:"environment,omitempty"`
	URL           string   `json:"url"`
	Filename      string   `json:"filename"`
	SHA1          string   `json:"sha1,omitempty"`
}

// ModProject 搜索命中的一个模组。
type ModProject struct {
	ID          string       `json:"id"`
	Slug        string       `json:"slug"`
	Title       string       `json:"title"`
	Author      string       `json:"author"`
	Description string       `json:"description"`
	Downloads   int64        `json:"downloads"`
	IconURL     string       `json:"icon_url"`
	Latest      string       `json:"latest_version,omitempty"`
	License     string       `json:"license,omitempty"`
	Versions    []string     `json:"versions"`
	ModVersions []ModVersion `json:"versions_detail,omitempty"`
}

// ModFile 实例里已装的一个模组 / 插件文件。
type ModFile struct {
	File    string `json:"file"`
	Enabled bool   `json:"enabled"`
	Size    int64  `json:"size"`
	Kind    string `json:"kind,omitempty"` // mod / plugin
}

// Modrinth 的搜索结果结构。
type mrSearchResp struct {
	Hits []struct {
		ProjectID     string   `json:"project_id"`
		Slug          string   `json:"slug"`
		Title         string   `json:"title"`
		Author        string   `json:"author"`
		Description   string   `json:"description"`
		Downloads     int64    `json:"downloads"`
		IconURL       string   `json:"icon_url"`
		LatestVersion string   `json:"latest_version"`
		License       string   `json:"license"`
		Versions      []string `json:"versions"`
	} `json:"hits"`
	TotalHits int `json:"total_hits"`
	Offset    int `json:"offset"`
}

// mrFile 一个可下载文件，带 sha1 用于校验。
type mrFile struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Hashes   struct {
		SHA1   string `json:"sha1"`
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
}

// mrVersion 是 GET /v2/project/{id}/version 返回的单个版本对象。
// 注意：项目详情 /v2/project/{id} 里的 versions 只是版本 ID 字符串数组，
// 版本对象必须打 /version 子接口；该接口的 environment 是字符串
// （server_only / client_and_server / client_only / unknown），没有 server_side 字段。
type mrVersion struct {
	ID            string   `json:"id"`
	VersionNumber string   `json:"version_number"`
	GameVersions  []string `json:"game_versions"`
	Loaders       []string `json:"loaders"`
	ServerSide    string   `json:"server_side"`
	ClientSide    string   `json:"client_side"`
	Environment   envList  `json:"environment"`
	Files         []mrFile `json:"files"`
}

// envList 兼容 environment 的两种形态：字符串（"server_only"）或数组（["client","server"]）。
type envList []string

func (e *envList) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*e = []string{s}
		return nil
	}
	var arr []string
	if err := json.Unmarshal(b, &arr); err != nil {
		return err
	}
	*e = arr
	return nil
}

// cachedProject 某个模组版本列表的短期缓存（已过滤成服务端可用的 ModVersion）。
type cachedProject struct {
	at       time.Time
	versions []ModVersion
}

var (
	modCacheMu sync.Mutex
	modCache   = map[string]cachedProject{}
)

// mrGet 请求 Modrinth API 并解码到 v。
func mrGet(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modrinthAPI+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.2")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("Modrinth 请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Modrinth 返回 HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("解析 Modrinth 响应失败: %w", err)
	}
	return nil
}

// SearchMods 按关键词搜索 Modrinth 上的模组或插件，可按 Minecraft 版本过滤。
// mc 可包含多个版本（空格分隔），它们之间是「或」的关系；为空则不加版本 facet。
// projectType 为 KindMod（默认）或 KindPlugin。不依赖具体实例，包级函数。
func SearchMods(ctx context.Context, query, mc, projectType, index string, limit, offset int) ([]ModProject, int, error) {
	q := url.Values{}
	q.Set("query", strings.TrimSpace(query))
	projectType = strings.ToLower(strings.TrimSpace(projectType))
	if projectType != KindPlugin {
		projectType = KindMod
	}
	// facets 格式：[[project_type:mod],[versions:1.21.4,versions:1.21.3]]。
	// 外层数组是 AND，内层数组是 OR：多个 MC 版本必须放进同一个内层数组，
	// 否则会变成「同时是 1.21.4 和 1.21.3」，结果永远为空。
	facets := [][]string{{"project_type:" + projectType}}
	if vs := strings.Fields(mc); len(vs) > 0 {
		group := make([]string, 0, len(vs))
		for _, v := range vs {
			group = append(group, "versions:"+v)
		}
		facets = append(facets, group)
	}
	b, _ := json.Marshal(facets)
	q.Set("facets", string(b))
	if index == "" {
		index = "downloads"
	}
	q.Set("index", index)
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	q.Set("limit", fmt.Sprintf("%d", limit))
	if offset < 0 {
		offset = 0
	}
	q.Set("offset", fmt.Sprintf("%d", offset))

	var r mrSearchResp
	if err := mrGet(ctx, "/v2/search?"+q.Encode(), &r); err != nil {
		return nil, 0, err
	}

	hits := make([]ModProject, 0, len(r.Hits))
	for _, h := range r.Hits {
		hits = append(hits, ModProject{
			ID:          h.ProjectID,
			Slug:        h.Slug,
			Title:       h.Title,
			Author:      h.Author,
			Description: h.Description,
			Downloads:   h.Downloads,
			IconURL:     h.IconURL,
			Latest:      h.LatestVersion,
			License:     h.License,
			Versions:    h.Versions,
		})
	}
	return hits, r.TotalHits, nil
}

// ProjectVersions 返回指定模组的版本列表（只保留服务端可用的版本），带 5 分钟缓存。
// 不依赖具体实例，包级函数。
func ProjectVersions(ctx context.Context, projectID string) ([]ModVersion, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("模组 ID 为空")
	}

	modCacheMu.Lock()
	if c, ok := modCache[projectID]; ok && time.Since(c.at) < 5*time.Minute {
		modCacheMu.Unlock()
		return c.versions, nil
	}
	modCacheMu.Unlock()

	// 版本对象列表走 /v2/project/{id}/version（不是 /v2/project/{id}）。
	var vers []mrVersion
	if err := mrGet(ctx, "/v2/project/"+url.PathEscape(projectID)+"/version", &vers); err != nil {
		return nil, err
	}
	filtered := filterServerVersions(vers)
	modCacheMu.Lock()
	modCache[projectID] = cachedProject{at: time.Now(), versions: filtered}
	modCacheMu.Unlock()
	return filtered, nil
}

// filterServerVersions 过滤服务端不可用的版本，并挑出下载 URL。
// 版本对象里没有 server_side 时用 environment 兜底：环境含 server 才算服务端可用。
func filterServerVersions(versions []mrVersion) []ModVersion {
	var out []ModVersion
	for _, v := range versions {
		ss := strings.ToLower(v.ServerSide)
		if ss == "" {
			// 兜底：environment 值如 client_and_server / client_only / server_only
			hasServer := false
			for _, e := range v.Environment {
				if strings.Contains(strings.ToLower(e), "server") {
					hasServer = true
					break
				}
			}
			if !hasServer {
				continue
			}
			ss = "required"
		} else if ss == "unsupported" {
			continue
		}
		// 只接受有 .jar 的版本：datapack 类版本的文件是 .zip，
		// 丢进 mods/ 会被 Minecraft 忽略，直接跳过更干净。
		var fileURL, fname, sha1 string
		found := false
		for _, f := range v.Files {
			if f.URL == "" {
				continue
			}
			if !strings.HasSuffix(strings.ToLower(f.Filename), ".jar") {
				continue
			}
			fileURL, fname, sha1, found = f.URL, f.Filename, f.Hashes.SHA1, true
			break
		}
		if !found {
			continue
		}
		out = append(out, ModVersion{
			ID:            v.ID,
			VersionNumber: v.VersionNumber,
			GameVersions:  v.GameVersions,
			Loaders:       v.Loaders,
			ServerSide:    ss,
			ClientSide:    v.ClientSide,
			Environment:   v.Environment,
			URL:           fileURL,
			Filename:      fname,
			SHA1:          sha1,
		})
	}
	return out
}

// FilterVersionsFor 按实例的 MC 版本与加载器过滤版本列表。
// mcVersion 非空时要求版本支持该 MC 版本；loaders 非空时要求版本加载器与之有交集
// （版本没写 loaders 时不做加载器判断，避免误杀）。
func FilterVersionsFor(versions []ModVersion, mcVersion string, loaders []string) []ModVersion {
	mcVersion = strings.TrimSpace(mcVersion)
	out := make([]ModVersion, 0, len(versions))
	for _, v := range versions {
		if mcVersion != "" && !containsFold(v.GameVersions, mcVersion) {
			continue
		}
		if len(loaders) > 0 && len(v.Loaders) > 0 && !intersectsFold(v.Loaders, loaders) {
			continue
		}
		out = append(out, v)
	}
	return out
}

func containsFold(list []string, target string) bool {
	for _, s := range list {
		if strings.EqualFold(s, target) {
			return true
		}
	}
	return false
}

func intersectsFold(a, b []string) bool {
	for _, x := range a {
		if containsFold(b, x) {
			return true
		}
	}
	return false
}

// resourceDir 实例的资源目录：模组 → mods/，插件 → plugins/；enabled=false 时为 *_disabled/。
func (m *Manager) resourceDir(kind string, enabled bool) string {
	dir := m.Config().ServerDir
	if dir == "" {
		dir = "."
	}
	base := "mods"
	if kind == KindPlugin {
		base = "plugins"
	}
	if !enabled {
		base += "_disabled"
	}
	return filepath.Join(dir, base)
}

// resourceLabel 资源类别的中文名（日志与提示用）。
func resourceLabel(kind string) string {
	if kind == KindPlugin {
		return "插件"
	}
	return "模组"
}

// safeModName 校验模组 / 插件文件名：只接受纯文件名，任何带路径成分的输入一律拒绝。
func safeModName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return ""
	}
	return name
}

// ListMods 返回当前实例已装的模组 / 插件（启用 + 禁用）。
// 目录由实例类型决定：Fabric / Forge / NeoForge → mods/，Paper / Purpur / Folia → plugins/。
func (m *Manager) ListMods() ([]ModFile, error) {
	kind, _, ok := m.Kind()
	if !ok {
		return nil, fmt.Errorf("实例类型 %s 不支持模组 / 插件管理", m.Config().Type)
	}
	enabled, err := os.ReadDir(m.resourceDir(kind, true))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	disabled, err := os.ReadDir(m.resourceDir(kind, false))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var out []ModFile
	for _, dirs := range []struct {
		entries []os.DirEntry
		on      bool
	}{{enabled, true}, {disabled, false}} {
		for _, e := range dirs.entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".jar") {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			out = append(out, ModFile{File: name, Enabled: dirs.on, Size: fi.Size(), Kind: kind})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Enabled != out[j].Enabled {
			return out[i].Enabled
		}
		return out[i].File < out[j].File
	})
	return out, nil
}

// InstallMod 下载并安装指定模组 / 插件版本到实例对应的资源目录（mods/ 或 plugins/）。
// 只接受与当前实例 MC 版本、加载器匹配的版本。进度与结果写入日志流，调用方应在 goroutine 中运行。
func (m *Manager) InstallMod(ctx context.Context, projectID, versionID string) {
	defer m.setMod(false, "")

	cfg := m.Config()
	kind, loaders, ok := KindForType(cfg.Type)
	if !ok {
		m.setMod(false, "")
		m.logLine(fmt.Sprintf("[安装失败] 实例类型 %s 不支持模组 / 插件管理", cfg.Type))
		return
	}
	label := resourceLabel(kind)
	fail := func(format string, a ...any) {
		m.logLine(fmt.Sprintf("["+label+"安装失败] "+format, a...))
	}
	m.setMod(true, "正在获取"+label+"信息…")

	versions, err := ProjectVersions(ctx, projectID)
	if err != nil {
		fail("%v", err)
		return
	}
	// 只允许安装与当前实例匹配的版本（MC 版本 + 加载器），防止装错版本不生效。
	matched := FilterVersionsFor(versions, cfg.McVersion, loaders)
	var target *ModVersion
	for i := range matched {
		if matched[i].ID == versionID {
			target = &matched[i]
			break
		}
	}
	if target == nil {
		exists := false
		for i := range versions {
			if versions[i].ID == versionID {
				exists = true
				break
			}
		}
		if exists {
			fail("版本 %s 与当前实例不匹配（实例：%s %s，需要加载器 %s）", versionID, cfg.Type, cfg.McVersion, strings.Join(loaders, " / "))
		} else {
			fail("%s %s 里找不到版本 %s（服务端不可用的版本会被过滤）", label, projectID, versionID)
		}
		return
	}
	if target.URL == "" {
		fail("版本 %s 没有可下载的文件", target.VersionNumber)
		return
	}

	dstDir := m.resourceDir(kind, true)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		fail("创建%s目录失败: %v", label, err)
		return
	}
	fileName := safeModName(target.Filename)
	if fileName == "" {
		fileName = fmt.Sprintf("%s.jar", sanitizeName(target.VersionNumber))
	}
	dst := filepath.Join(dstDir, fileName)

	m.setMod(true, "正在下载"+label+" … 0%")
	m.logLine(fmt.Sprintf("[%s下载] %s v%s → %s", label, target.GameVersions, target.VersionNumber, dst))
	if err := downloadWithRetry(ctx, dst, target.URL, target.SHA1, func(pct int) {
		m.setMod(true, fmt.Sprintf("正在下载%s … %d%%", label, pct))
	}, 3); err != nil {
		fail("%v", err)
		return
	}
	if target.SHA1 != "" {
		m.logLine("[" + label + "下载] sha1 校验通过")
	}
	m.logLine(fmt.Sprintf("[%s已安装] %s（启用中，重启服务器后生效）", label, fileName))
}

// ToggleMod 启用或禁用一个已装模组 / 插件：启用 = 文件在 mods/（或 plugins/），禁用 = 移到 *_disabled/。
func (m *Manager) ToggleMod(file string) (bool, error) {
	kind, _, ok := m.Kind()
	if !ok {
		return false, fmt.Errorf("实例类型 %s 不支持模组 / 插件管理", m.Config().Type)
	}
	label := resourceLabel(kind)
	if st := m.Status(); st == StatusRunning || st == StatusStarting {
		return false, fmt.Errorf("服务器运行中，请先停止再调整%s", label)
	}
	name := safeModName(file)
	if name == "" {
		return false, fmt.Errorf("非法的%s文件名: %q", label, file)
	}
	enabled, disabled := m.resourceDir(kind, true), m.resourceDir(kind, false)
	src, dstDir := filepath.Join(enabled, name), disabled
	if _, err := os.Stat(src); err != nil {
		// 不在启用目录里，试着从禁用目录启用
		src = filepath.Join(disabled, name)
		if _, err := os.Stat(src); err != nil {
			return false, fmt.Errorf("找不到%s %s", label, name)
		}
		dstDir = enabled
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return false, fmt.Errorf("创建目录失败: %w", err)
	}
	if err := os.Rename(src, filepath.Join(dstDir, name)); err != nil {
		return false, fmt.Errorf("移动%s失败: %w", label, err)
	}
	on := dstDir == enabled
	m.logLine(fmt.Sprintf("[%s] %s → %s", label, name, map[bool]string{true: "已启用", false: "已禁用"}[on]))
	return on, nil
}

// RemoveMod 删除一个已装模组 / 插件（启用或禁用目录都查）。
func (m *Manager) RemoveMod(file string) error {
	kind, _, ok := m.Kind()
	if !ok {
		return fmt.Errorf("实例类型 %s 不支持模组 / 插件管理", m.Config().Type)
	}
	label := resourceLabel(kind)
	if st := m.Status(); st == StatusRunning || st == StatusStarting {
		return fmt.Errorf("服务器运行中，请先停止再删除%s", label)
	}
	name := safeModName(file)
	if name == "" {
		return fmt.Errorf("非法的%s文件名: %q", label, file)
	}
	for _, d := range []string{m.resourceDir(kind, true), m.resourceDir(kind, false)} {
		p := filepath.Join(d, name)
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if err := os.Remove(p); err != nil {
			return fmt.Errorf("删除%s失败: %w", label, err)
		}
		m.logLine(fmt.Sprintf("[%s已删除] %s", label, name))
		return nil
	}
	return fmt.Errorf("找不到%s %s", label, name)
}

// ModDownloadStatus 当前模组安装进度。
func (m *Manager) ModDownloadStatus() (busy bool, text string) {
	m.modMu.Lock()
	defer m.modMu.Unlock()
	return m.modBusy, m.modText
}

// TryBeginModInstall 原子认领模组安装任务：已有任务在跑时返回 false。
// 避免两个并发的 install 请求同时通过 busy 检查。
func (m *Manager) TryBeginModInstall() bool {
	m.modMu.Lock()
	defer m.modMu.Unlock()
	if m.modBusy {
		return false
	}
	m.modBusy = true
	m.modText = "正在获取模组信息…"
	return true
}

func (m *Manager) setMod(busy bool, text string) {
	m.modMu.Lock()
	m.modBusy, m.modText = busy, text
	m.modMu.Unlock()
}

// downloadWithRetry 带重试的下载：失败后指数退避重试（1s / 2s / 4s）。
// expectedSHA1 非空时边下边校验（下载器内部用临时文件，失败不会留下损坏文件）。
func downloadWithRetry(ctx context.Context, dst, src, expectedSHA1 string, onProgress func(pct int), attempts int) error {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			wait := time.Duration(1<<(i-1)) * time.Second
			m_wait(ctx, wait)
		}
		lastErr = downloadFile(ctx, dst, src, expectedSHA1, onProgress)
		if lastErr == nil {
			return nil
		}
	}
	return fmt.Errorf("下载失败（重试 %d 次）: %w", attempts, lastErr)
}

// m_wait 可被 ctx 取消的等待。
func m_wait(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}
