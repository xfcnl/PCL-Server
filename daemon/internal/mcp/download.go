package mcp

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"pcldaemon/internal/daemon"
	"pcldaemon/internal/javaenv"
	stypes "pcldaemon/internal/servertypes"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

const downloadUA = "pcldaemon-mcp/0.2"

// ServerTypes 服务端类型元数据（Go 版支持状态）。
var ServerTypes = []struct {
	Name        string
	Description string
	Supported   bool
}{
	{"Vanilla", "原版服务端（官方 server.jar）", true},
	{"Paper", "高性能插件服务端（PaperMC）", true},
	{"Purpur", "Paper 下游，更多可配置项", true},
	{"Folia", "Paper 多线程分区分服分支", false},
	{"Fabric", "轻量级模组加载器", true},
	{"Forge", "经典模组加载器（安装器安装）", true},
	{"NeoForge", "Forge 社区分支（安装器安装）", true},
	{"Mohist", "插件+模组混合端", false},
	{"Spigot", "经典插件平台", false},
	{"Sponge", "插件平台（Sponge API）", false},
}

// ---------- Vanilla（复用 daemon 包：官方源 + BMCLAPI 镜像回退 + SHA1） ----------

// VanillaVersions 在线拉取版本列表。
func VanillaVersions(ctx context.Context) ([]string, string, error) {
	return daemon.VanillaVersionList(ctx)
}

// ---------- Paper（转发 servertypes 共享包） ----------

// PaperVersions 列出 Paper 支持的 MC 版本（新→旧扁平列表）。
func PaperVersions(ctx context.Context) ([]string, error) {
	groups, err := stypes.ListVersions(ctx, "Paper")
	if err != nil {
		return nil, err
	}
	var all []string
	for _, g := range groups {
		for _, it := range g.Items {
			all = append(all, it.Version)
		}
	}
	return all, nil
}

// PaperBuild Paper 构建信息。
type PaperBuild = stypes.PaperBuild

// PaperBuilds 列出某 MC 版本的全部构建（降序）。
func PaperBuilds(ctx context.Context, mcVersion string) ([]PaperBuild, error) {
	return stypes.PaperBuilds(ctx, mcVersion)
}

// DownloadPaper 下载 Paper 构建并按 SHA256 校验。
func DownloadPaper(ctx context.Context, dst string, b PaperBuild) error {
	return downloadTo(ctx, dst, b.Downloads.ServerDefault.URL, b.Downloads.ServerDefault.Checksums.SHA256)
}

// ---------- 通用下载（带 SHA256 校验） ----------

func downloadTo(ctx context.Context, dst, url, expectSHA256 string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", downloadUA)
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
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
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hasher), resp.Body); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if expectSHA256 != "" {
		if got := hex.EncodeToString(hasher.Sum(nil)); got != strings.ToLower(expectSHA256) {
			_ = os.Remove(dst)
			return fmt.Errorf("SHA256 校验失败（期望 %s，实际 %s），已删除损坏文件", expectSHA256, got)
		}
	}
	return nil
}

// DownloadVanillaJar 下载原版 server.jar 并按 Mojang 清单的 SHA1 校验。
func DownloadVanillaJar(ctx context.Context, dst, url, expectSHA1 string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", downloadUA)
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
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
	h := sha1.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if expectSHA1 != "" {
		if got := hex.EncodeToString(h.Sum(nil)); got != strings.ToLower(expectSHA1) {
			_ = os.Remove(dst)
			return fmt.Errorf("SHA1 校验失败（期望 %s，实际 %s），已删除损坏文件", expectSHA1, got)
		}
	}
	return nil
}

// ---------- Java 检测 ----------

// DetectJava 扫描 PATH、JAVA_HOME、常见安装目录与托管目录，返回 "厂商 版本 | 路径" 行。
// 检测逻辑与 daemon 共用 internal/javaenv。
func DetectJava(ctx context.Context) []string {
	var out []string
	for _, j := range javaenv.Detect(ctx, true) {
		out = append(out, fmt.Sprintf("- %s %s | %s", j.Vendor, j.Version, j.Path))
	}
	return out
}

// VanillaDownloadInfo 返回原版 server.jar 的下载地址与 SHA1（转发 daemon 包）。
func VanillaDownloadInfo(ctx context.Context, version string) (url, sha1Hex string, err error) {
	return daemon.VanillaDownloadInfo(ctx, version)
}

// DownloadTyped 按类型元数据下载并校验（转发 servertypes）。
func DownloadTyped(ctx context.Context, dst string, dl stypes.Download) error {
	if dl.SHA256 != "" {
		return downloadTo(ctx, dst, dl.URL, dl.SHA256)
	}
	if dl.SHA1 != "" {
		return DownloadVanillaJar(ctx, dst, dl.URL, dl.SHA1)
	}
	return downloadTo(ctx, dst, dl.URL, "")
}
