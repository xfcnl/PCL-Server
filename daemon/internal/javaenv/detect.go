package javaenv

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Installation 一个可用的 Java 安装。
type Installation struct {
	Path    string `json:"path"`           // java 可执行文件完整路径
	Home    string `json:"home,omitempty"` // JAVA_HOME（bin 的上一级目录）
	Version string `json:"version"`        // 如 21.0.5、1.8.0_412
	Major   int    `json:"major"`          // 主版本：8 / 17 / 21 …
	Vendor  string `json:"vendor,omitempty"`
	Managed bool   `json:"managed,omitempty"` // 由本程序自动下载到托管目录
}

// DefaultRoot 返回托管 Java 的存放目录（<数据目录>/java）。
func DefaultRoot() string {
	if v := strings.TrimSpace(os.Getenv("PCL_JAVA_DIR")); v != "" {
		return v
	}
	if d := strings.TrimSpace(os.Getenv("PCL_DESKTOP_DATA")); d != "" {
		return filepath.Join(d, "java")
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "PCL.Server", "java")
	}
	if cfg, err := os.UserCacheDir(); err == nil {
		return filepath.Join(cfg, "PCL.Server", "java")
	}
	return filepath.Join(".", "java")
}

// probe 运行 `<exe> -version` 解析版本信息；测试中可替换。
var probe = probeJava

var (
	detectMu  sync.Mutex
	detectAt  time.Time
	detectVal []Installation
	detectTTL = 5 * time.Minute
)

// Detect 返回检测到的 Java 列表（带 5 分钟缓存）。refresh=true 时强制重新检测。
func Detect(ctx context.Context, refresh bool) []Installation {
	detectMu.Lock()
	if !refresh && detectVal != nil && time.Since(detectAt) < detectTTL {
		out := append([]Installation(nil), detectVal...)
		detectMu.Unlock()
		return out
	}
	detectMu.Unlock()

	list := detectFresh(ctx)

	detectMu.Lock()
	detectVal, detectAt = list, time.Now()
	detectMu.Unlock()
	return append([]Installation(nil), list...)
}

// ResetDetectCache 清空检测缓存（测试或刚安装完 Java 后调用）。
func ResetDetectCache() {
	detectMu.Lock()
	detectVal, detectAt = nil, time.Time{}
	detectMu.Unlock()
}

// detectFresh 扫描 PATH / JAVA_HOME / 常见安装目录 / 托管目录并逐个探测。
func detectFresh(ctx context.Context) []Installation {
	exe := "java"
	if runtime.GOOS == "windows" {
		exe = "java.exe"
	}
	var candidates []string

	if home := os.Getenv("JAVA_HOME"); home != "" {
		candidates = append(candidates, filepath.Join(home, "bin", exe))
	}
	if p, err := exec.LookPath("java"); err == nil {
		candidates = append(candidates, p)
	}

	var patterns []string
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			root := os.Getenv(env)
			if root == "" {
				continue
			}
			patterns = append(patterns,
				filepath.Join(root, "Java", "*", "bin", "java.exe"),
				filepath.Join(root, "Eclipse Adoptium", "*", "bin", "java.exe"),
				filepath.Join(root, "Eclipse Foundation", "*", "bin", "java.exe"),
				filepath.Join(root, "Zulu", "*", "bin", "java.exe"),
				filepath.Join(root, "Microsoft", "jdk*", "bin", "java.exe"),
				filepath.Join(root, "Amazon Corretto", "*", "bin", "java.exe"),
				filepath.Join(root, "BellSoft", "*", "bin", "java.exe"),
				filepath.Join(root, "Semeru", "*", "bin", "java.exe"),
			)
		}
	} else {
		patterns = append(patterns,
			"/usr/lib/jvm/*/bin/java",
			"/usr/java/*/bin/java",
			"/opt/java/*/bin/java",
			"/Library/Java/JavaVirtualMachines/*/Contents/Home/bin/java",
		)
		if home, err := os.UserHomeDir(); err == nil {
			patterns = append(patterns, filepath.Join(home, ".sdkman", "candidates", "java", "*", "bin", "java"))
		}
	}
	// 托管目录：<root>/java-<major>/bin/java(.exe)
	patterns = append(patterns, filepath.Join(DefaultRoot(), "java-*", "bin", exe))

	for _, pattern := range patterns {
		matches, _ := filepath.Glob(pattern)
		candidates = append(candidates, matches...)
	}

	managedRoot := filepath.Clean(DefaultRoot())
	seen := map[string]bool{}
	var out []Installation
	for _, path := range candidates {
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		key := abs
		if runtime.GOOS == "windows" {
			key = strings.ToLower(abs)
		}
		if seen[key] {
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			continue
		}
		seen[key] = true
		inst, ok := probe(ctx, abs)
		if !ok {
			continue
		}
		if rel, err := filepath.Rel(managedRoot, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			inst.Managed = true
		}
		out = append(out, inst)
	}

	// 排序：主版本升序 → 同版本托管优先
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Major != out[j].Major {
			return out[i].Major < out[j].Major
		}
		if out[i].Managed != out[j].Managed {
			return out[i].Managed
		}
		return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path)
	})
	return out
}

// probeJava 运行 `java -version` 并解析主版本；解析不了视为不可用。
func probeJava(ctx context.Context, exe string) (Installation, bool) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, "-version")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return Installation{}, false
	}
	vendor, ver := ParseVersionOutput(string(out))
	major := ParseVersion(ver)
	if ver == "" || major == 0 {
		return Installation{}, false
	}
	home := filepath.Dir(filepath.Dir(exe))
	return Installation{Path: exe, Home: home, Version: ver, Major: major, Vendor: vendor}, true
}

// ParseVersionOutput 从 `java -version` 的输出里提取版本号与厂商。
// 兼容 Oracle/OpenJDK 的 `openjdk version "21.0.5" 2024-10-15 LTS` 以及新的 `openjdk 21.0.5 2024-10-15` 写法。
func ParseVersionOutput(out string) (vendor, version string) {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	first := ""
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			first = l
			break
		}
	}
	if i := strings.Index(first, "\""); i >= 0 {
		rest := first[i+1:]
		if j := strings.Index(rest, "\""); j >= 0 {
			version = rest[:j]
		}
	}
	if version == "" {
		// 新写法：openjdk 21.0.5 2024-10-15
		fields := strings.Fields(first)
		for _, f := range fields {
			if ParseVersion(f) > 0 && strings.ContainsAny(f, "0123456789") {
				if _, err := parseDotNumber(f); err == nil {
					version = f
					break
				}
			}
		}
	}

	lower := strings.ToLower(out)
	switch {
	case strings.Contains(lower, "temurin"), strings.Contains(lower, "adoptopenjdk"):
		vendor = "Eclipse Temurin"
	case strings.Contains(lower, "microsoft"):
		vendor = "Microsoft OpenJDK"
	case strings.Contains(lower, "zulu"):
		vendor = "Azul Zulu"
	case strings.Contains(lower, "graalvm"):
		vendor = "GraalVM"
	case strings.Contains(lower, "corretto"):
		vendor = "Amazon Corretto"
	case strings.Contains(lower, "bellsoft"), strings.Contains(lower, "liberica"):
		vendor = "BellSoft Liberica"
	default:
		vendor = "OpenJDK"
	}
	return vendor, version
}

func parseDotNumber(s string) (string, error) {
	// 只接受形如 21 / 21.0.5 / 1.8.0_412 的版本 token
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' && r != '_' && r != '+' {
			return "", errNotNumber
		}
	}
	if s == "" {
		return "", errNotNumber
	}
	return s, nil
}

type versionErr string

func (e versionErr) Error() string { return string(e) }

const errNotNumber = versionErr("not a version number")

// PickFor 为某 Minecraft 版本挑选最合适的 Java：
// 优先主版本完全一致；否则选高于要求的最小主版本；都达不到要求返回 nil。
// required 为 0（无法识别 MC 版本）时返回主版本最高的一个。
func PickFor(mcVersion string, installs []Installation) *Installation {
	if len(installs) == 0 {
		return nil
	}
	req := RequiredMajor(mcVersion)
	if req == 0 {
		best := 0
		for i := 1; i < len(installs); i++ {
			if installs[i].Major > installs[best].Major ||
				(installs[i].Major == installs[best].Major && installs[i].Managed && !installs[best].Managed) {
				best = i
			}
		}
		out := installs[best]
		return &out
	}
	exact, higher := -1, -1
	for i := range installs {
		m := installs[i].Major
		switch {
		case m == req:
			if exact < 0 || (installs[i].Managed && !installs[exact].Managed) {
				exact = i
			}
		case m > req:
			if higher < 0 || m < installs[higher].Major || (m == installs[higher].Major && installs[i].Managed && !installs[higher].Managed) {
				higher = i
			}
		}
	}
	if exact >= 0 {
		out := installs[exact]
		return &out
	}
	if higher >= 0 {
		out := installs[higher]
		return &out
	}
	return nil
}
