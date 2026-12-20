package daemon

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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
		req.Header.Set("User-Agent", "pcldaemon/0.1")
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
func (m *Manager) VersionGroups(ctx context.Context) ([]VersionGroup, error) {
	m.mfMu.Lock()
	if m.manifest != nil && time.Since(m.manifestAt) < 10*time.Minute {
		mf := m.manifest
		m.mfMu.Unlock()
		return groupManifest(mf), nil
	}
	m.mfMu.Unlock()

	mf, err := fetchManifest(ctx)
	if err != nil {
		return nil, err
	}
	m.mfMu.Lock()
	m.manifest = mf
	m.manifestAt = time.Now()
	m.mfMu.Unlock()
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

// VanillaVersionList 返回全部版本 ID（按清单顺序）与最新正式版，供 MCP 等调用方使用。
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
func (m *Manager) DownloadStatus() (busy bool, text string) {
	m.dlMu.Lock()
	defer m.dlMu.Unlock()
	return m.dlBusy, m.dlText
}

// setDownloadText 仅更新下载进度文案（busy 标志由 BeginDownload/EndDownload 管理）。
func (m *Manager) setDownloadText(text string) {
	m.dlMu.Lock()
	m.dlText = text
	m.dlMu.Unlock()
}

// BeginDownload 原子地认领下载任务：已有任务进行中或服务器运行中则拒绝。
// 返回 nil 表示调用方获得了下载权，结束后必须调用 EndDownload。
func (m *Manager) BeginDownload() error {
	m.dlMu.Lock()
	defer m.dlMu.Unlock()
	if m.dlBusy {
		return errors.New("已有下载任务进行中")
	}
	if m.Status() != StatusStopped {
		return errors.New("服务器运行中，请先停止再下载新实例")
	}
	m.dlBusy = true
	m.dlText = "正在获取版本信息…"
	return nil
}

// EndDownload 释放下载任务标志。
func (m *Manager) EndDownload() {
	m.dlMu.Lock()
	m.dlBusy = false
	m.dlText = ""
	m.dlMu.Unlock()
}

// DownloadVanilla 下载指定版本的 Vanilla 服务端并切换为当前实例。
// 调用方需先通过 BeginDownload 认领任务，并在 goroutine 中运行、结束后 EndDownload。
// agreeEula 为 false 时不写入 eula.txt（须由用户在前端显式同意）。
func (m *Manager) DownloadVanilla(ctx context.Context, version, name string, agreeEula, autoStart bool) {
	defer m.EndDownload()

	fail := func(format string, a ...any) {
		m.logLine(fmt.Sprintf("[下载失败] "+format, a...))
	}

	m.logLine("[下载] 获取版本清单…")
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

	m.setDownloadText("正在解析服务端下载地址…")
	serverURL, sha1Hex, err := resolveServerJarURL(ctx, vurl)
	if err != nil {
		fail("%v", err)
		return
	}

	if name == "" {
		name = version
	}
	base := m.Config().ServerDir
	if base == "" {
		base = "servers"
	}
	instDir := filepath.Join(base, sanitizeName(name))
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		fail("创建目录失败: %v", err)
		return
	}
	jarPath := filepath.Join(instDir, "server.jar")

	m.logLine(fmt.Sprintf("[下载] %s → %s", serverURL, jarPath))
	if err := downloadFile(ctx, jarPath, serverURL, sha1Hex, func(pct int) {
		m.setDownloadText(fmt.Sprintf("正在下载 server.jar … %d%%", pct))
	}); err != nil {
		fail("%v", err)
		return
	}

	// EULA：必须由用户在前端勾选同意后才写入，绝不代签。
	if agreeEula {
		if err := os.WriteFile(filepath.Join(instDir, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
			m.logLine(fmt.Sprintf("[提示] eula.txt 写入失败: %v（首次启动前需手动同意 EULA）", err))
		} else {
			m.logLine("[下载] 已写入 eula.txt（用户已在前端同意 Minecraft EULA）")
		}
	} else {
		m.logLine("[下载] 未写入 eula.txt：首次启动前需在安装目录手动同意 EULA")
	}

	cfg := m.Config()
	cfg.Name = name
	cfg.ServerDir = instDir
	cfg.Jar = "server.jar"
	if err := m.SaveConfig(cfg); err != nil {
		fail("保存配置失败: %v", err)
		return
	}
	m.logLine(fmt.Sprintf("[下载完成] %s 已就绪，实例已切换", name))

	if autoStart {
		m.logLine("[下载] 自动启动服务器…")
		if err := m.Start(context.Background()); err != nil {
			m.logLine(fmt.Sprintf("[启动失败] %v", err))
		}
	}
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
		req.Header.Set("User-Agent", "pcldaemon/0.1")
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

// downloadFile 流式下载到本地，边下边算 SHA1；expectedSHA1 非空时校验完整性，
// 不匹配则删除文件并报错。onProgress 回调进度百分比（-1 表示未知总大小）。
func downloadFile(ctx context.Context, dst, url, expectedSHA1 string, onProgress func(pct int)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.1")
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

	if expectedSHA1 != "" {
		actual := hex.EncodeToString(hasher.Sum(nil))
		if actual != strings.ToLower(expectedSHA1) {
			_ = os.Remove(dst)
			return fmt.Errorf("SHA1 校验失败（期望 %s，实际 %s），已删除损坏文件", expectedSHA1, actual)
		}
	}
	onProgress(100)
	return nil
}
