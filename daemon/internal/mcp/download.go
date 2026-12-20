package mcp

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"pcldaemon/internal/daemon"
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
	{"Purpur", "Paper 下游，更多可配置项", false},
	{"Folia", "Paper 多线程分区分服分支", false},
	{"Fabric", "轻量级模组加载器", false},
	{"Forge", "经典模组加载器", false},
	{"NeoForge", "Forge 社区分支", false},
	{"Mohist", "插件+模组混合端", false},
	{"Spigot", "经典插件平台", false},
	{"Sponge", "插件平台（Sponge API）", false},
}

// ---------- Vanilla（复用 daemon 包：官方源 + BMCLAPI 镜像回退 + SHA1） ----------

// VanillaVersions 在线拉取版本列表。
func VanillaVersions(ctx context.Context) ([]string, string, error) {
	return daemon.VanillaVersionList(ctx)
}

// ---------- Paper（PaperMC Fill API v3，旧 v2 已被官方 410 下线） ----------

const paperBase = "https://fill.papermc.io/v3/projects/paper"

func paperGet(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", downloadUA)
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, url)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// PaperVersions 列出 Paper 支持的 MC 版本（按家族从新到旧）。
func PaperVersions(ctx context.Context) ([]string, error) {
	var out struct {
		Versions map[string][]string `json:"versions"`
	}
	if err := paperGet(ctx, paperBase, &out); err != nil {
		return nil, err
	}
	families := make([]string, 0, len(out.Versions))
	for fam := range out.Versions {
		families = append(families, fam)
	}
	// 家族号从新到旧排序（"26.4" > "1.21" > "1.20"…）
	sort.Slice(families, func(i, j int) bool {
		a, b := famKey(families[i]), famKey(families[j])
		for k := 0; k < 3; k++ {
			ai, bi := a[k], b[k]
			if ai != bi {
				return ai > bi
			}
		}
		return families[i] > families[j]
	})
	var all []string
	for _, fam := range families {
		all = append(all, out.Versions[fam]...) // 家族内已是新→旧
	}
	return all, nil
}

// famKey 提取家族号的前三段数字（非数字段记 0）。
func famKey(fam string) [3]int {
	var key [3]int
	parts := strings.SplitN(fam, ".", 3)
	for i := 0; i < len(parts) && i < 3; i++ {
		n := 0
		for _, c := range parts[i] {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
		}
		key[i] = n
	}
	return key
}

// paperBuild 一个可用构建（Fill API v3）。
type paperBuild struct {
	ID        int `json:"id"`
	Downloads struct {
		ServerDefault struct {
			Name      string `json:"name"`
			URL       string `json:"url"`
			Checksums struct {
				SHA256 string `json:"sha256"`
			} `json:"checksums"`
		} `json:"server:default"`
	} `json:"downloads"`
}

// PaperBuilds 列出某 MC 版本的全部构建（升序）。
func PaperBuilds(ctx context.Context, mcVersion string) ([]paperBuild, error) {
	var out []paperBuild
	url := fmt.Sprintf("%s/versions/%s/builds", paperBase, mcVersion)
	if err := paperGet(ctx, url, &out); err != nil {
		return nil, err
	}
	return out, nil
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

// DownloadPaper 下载 Paper 构建并按 build 信息里的 SHA256 校验。
func DownloadPaper(ctx context.Context, dst string, b paperBuild) error {
	return downloadTo(ctx, dst, b.Downloads.ServerDefault.URL, b.Downloads.ServerDefault.Checksums.SHA256)
}

// ---------- Java 检测 ----------

// DetectJava 扫描 PATH 与常见安装目录，返回 "厂商 版本 | 路径" 行。
func DetectJava(ctx context.Context) []string {
	var candidates []string
	if p, err := exec.LookPath("java"); err == nil {
		candidates = append(candidates, p)
	}
	var roots []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if v := os.Getenv(env); v != "" {
			roots = append(roots,
				filepath.Join(v, "Java", "*", "bin", "java.exe"),
				filepath.Join(v, "Eclipse Adoptium", "*", "bin", "java.exe"),
				filepath.Join(v, "Zulu", "*", "bin", "java.exe"),
				filepath.Join(v, "Microsoft", "jdk*", "bin", "java.exe"),
			)
		}
	}
	if runtime.GOOS != "windows" {
		roots = append(roots, "/usr/lib/jvm/*/bin/java", "/opt/java/*/bin/java")
	}
	for _, pattern := range roots {
		matches, _ := filepath.Glob(pattern)
		candidates = append(candidates, matches...)
	}

	seen := map[string]bool{}
	var out []string
	for _, exe := range candidates {
		if exe == "" {
			continue
		}
		if runtime.GOOS == "windows" {
			exe = strings.ToLower(exe)
		}
		if seen[exe] {
			continue
		}
		seen[exe] = true
		if v, ver := probeJava(ctx, exe); ver != "" {
			out = append(out, fmt.Sprintf("- %s %s | %s", v, ver, exe))
		}
	}
	return out
}

// probeJava 运行 java -version 解析版本号。
func probeJava(ctx context.Context, exe string) (vendor, version string) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, "-version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", ""
	}
	first := strings.SplitN(string(out), "\n", 2)[0]
	// 形如：openjdk version "21.0.5" 2024-10-15 LTS
	if i := strings.Index(first, "\""); i >= 0 {
		rest := first[i+1:]
		if j := strings.Index(rest, "\""); j >= 0 {
			version = rest[:j]
		}
	}
	switch {
	case strings.Contains(first, "Temurin"), strings.Contains(first, "AdoptOpenJDK"):
		vendor = "Eclipse Temurin"
	case strings.Contains(first, "Microsoft"):
		vendor = "Microsoft OpenJDK"
	case strings.Contains(first, "Zulu"):
		vendor = "Azul Zulu"
	case strings.Contains(first, "GraalVM"):
		vendor = "GraalVM"
	default:
		vendor = "JDK"
	}
	return vendor, version
}

// VanillaDownloadInfo 返回原版 server.jar 的下载地址与 SHA1（转发 daemon 包）。
func VanillaDownloadInfo(ctx context.Context, version string) (url, sha1Hex string, err error) {
	return daemon.VanillaDownloadInfo(ctx, version)
}
