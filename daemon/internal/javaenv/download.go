package javaenv

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// apiBase Adoptium API 地址；测试可替换。
var apiBase = "https://api.adoptium.net"

var dlClient = &http.Client{Timeout: 20 * time.Minute}

type adoptiumAsset struct {
	Binary struct {
		Package struct {
			Checksum     string `json:"checksum"`
			ChecksumType string `json:"checksum_type"`
			Link         string `json:"link"`
			Name         string `json:"name"`
			Size         int64  `json:"size"`
		} `json:"package"`
	} `json:"binary"`
	ReleaseName string `json:"release_name"`
	Version     struct {
		Semver string `json:"semver"`
		Major  int    `json:"major"`
	} `json:"version"`
}

func adoptiumOS() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	case "darwin":
		return "mac"
	default:
		return "linux"
	}
}

// adoptiumArch 把 GOARCH 映射成 Adoptium API / 镜像目录使用的架构名（amd64 → x64，arm64 → aarch64）。
func adoptiumArch() string { return adoptiumArchFor(runtime.GOARCH) }

func adoptiumArchFor(goarch string) string {
	switch goarch {
	case "amd64":
		return "x64"
	case "arm64":
		return "aarch64"
	case "386":
		return "x86"
	default:
		return goarch
	}
}

func javaExeName() string {
	if runtime.GOOS == "windows" {
		return "java.exe"
	}
	return "java"
}

func majorDir(major int) string {
	return filepath.Join(DefaultRoot(), fmt.Sprintf("java-%d", major))
}

// Managed 返回托管目录中指定主版本且可运行的 Java；没有或不工作返回 nil。
func Managed(major int) *Installation {
	exe := filepath.Join(majorDir(major), "bin", javaExeName())
	if _, err := os.Stat(exe); err != nil {
		return nil
	}
	inst, ok := probe(context.Background(), exe)
	if !ok || inst.Major != major {
		return nil
	}
	inst.Managed = true
	return &inst
}

// ---------- 国内镜像与下载源 ----------

// defaultAdoptiumMirror 清华 TUNA 的 Adoptium 镜像（国内直连较快）。
// 环境变量 PCL_ADOPTIUM_MIRROR 可覆盖地址；设为 off / none 可关闭镜像（只用 Adoptium API 返回的官方链接）。
const defaultAdoptiumMirror = "https://mirrors.tuna.tsinghua.edu.cn/Adoptium"

var mirrorProbeClient = &http.Client{Timeout: 6 * time.Second}

func adoptiumMirror() string {
	if v, ok := os.LookupEnv("PCL_ADOPTIUM_MIRROR"); ok {
		v = strings.TrimSpace(v)
		if v == "" || strings.EqualFold(v, "off") || strings.EqualFold(v, "none") {
			return ""
		}
		return strings.TrimRight(v, "/")
	}
	return defaultAdoptiumMirror
}

// adoptiumPkg 一次安装所需的包信息（来自 API 或镜像目录）。
type adoptiumPkg struct {
	Name     string
	Link     string
	Expected string // 非空表示下载后必须匹配的 SHA-256（小写十六进制）
}

func isHex(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

// pickSHA256 从 API 的 checksum / checksum_type 字段决定是否校验：
// 新版 API 已不返回 checksum_type，此时 64 位十六进制值按 sha256 处理。
func pickSHA256(checksum, checksumType string) (string, bool) {
	c := strings.ToLower(strings.TrimSpace(checksum))
	if c == "" {
		return "", false
	}
	if checksumType != "" && !strings.EqualFold(checksumType, "sha256") {
		return "", false
	}
	if checksumType == "" && !(len(c) == 64 && isHex(c)) {
		return "", false
	}
	return c, true
}

// quickReachable 用 Range 请求快速探测镜像是否可用（6 秒超时）。
func quickReachable(ctx context.Context, url string) bool {
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "pcldaemon/0.3")
	req.Header.Set("Range", "bytes=0-0")
	resp, err := mirrorProbeClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusOK
}

// queryAdoptium 向 Adoptium API 查询指定主版本 JRE 的下载信息。
func queryAdoptium(ctx context.Context, major int) (adoptiumPkg, error) {
	apiURL := fmt.Sprintf("%s/v3/assets/latest/%d/hotspot?os=%s&architecture=%s&image_type=jre&vendor=eclipse",
		strings.TrimRight(apiBase, "/"), major, adoptiumOS(), adoptiumArch())
	actx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(actx, http.MethodGet, apiURL, nil)
	if err != nil {
		return adoptiumPkg{}, err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.3")
	req.Header.Set("Accept", "application/json")
	resp, err := dlClient.Do(req)
	if err != nil {
		return adoptiumPkg{}, fmt.Errorf("查询 Adoptium 失败: %v", err)
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if rerr != nil {
		return adoptiumPkg{}, fmt.Errorf("读取 Adoptium 响应失败: %v", rerr)
	}
	if resp.StatusCode != http.StatusOK {
		return adoptiumPkg{}, fmt.Errorf("Adoptium 返回 HTTP %d", resp.StatusCode)
	}
	var assets []adoptiumAsset
	if err := json.Unmarshal(body, &assets); err != nil {
		return adoptiumPkg{}, fmt.Errorf("解析 Adoptium 响应失败: %v", err)
	}
	var picked *adoptiumAsset
	var expected string
	for i := range assets {
		p := assets[i].Binary.Package
		if p.Link == "" {
			continue
		}
		c, ok := pickSHA256(p.Checksum, p.ChecksumType)
		if ok {
			picked, expected = &assets[i], c
			break
		}
		if picked == nil {
			picked = &assets[i]
		}
	}
	if picked == nil {
		return adoptiumPkg{}, fmt.Errorf("Adoptium 没有提供 Java %d 的 JRE 构建（%s/%s）", major, adoptiumOS(), adoptiumArch())
	}
	p := picked.Binary.Package
	return adoptiumPkg{Name: p.Name, Link: p.Link, Expected: expected}, nil
}

var jreFileRe = regexp.MustCompile(`href="(OpenJDK(\d+)U-jre_[A-Za-z0-9_]+_hotspot_[0-9][0-9._]*\.(?:zip|tar\.gz))"`)

// compareVerKey 比较 "21.0.13.1_2" 这类版本串（点与下划线分段，按数字比较）。
func compareVerKey(a, b string) int {
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == '_' })
	}
	pa, pb := split(a), split(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		x, y := 0, 0
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// pickFromMirrorListing 在镜像目录（<mirror>/<major>/jre/<arch>/<os>/）的索引页里挑版本号最新的 JRE 文件。
// 用于 Adoptium API 不可达（国内网络常见）时直接走镜像安装，此时没有官方校验值。
func pickFromMirrorListing(ctx context.Context, mirror string, major int) (adoptiumPkg, error) {
	dirURL := fmt.Sprintf("%s/%d/jre/%s/%s/", mirror, major, adoptiumArch(), adoptiumOS())
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, dirURL, nil)
	if err != nil {
		return adoptiumPkg{}, err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.3")
	resp, err := mirrorProbeClient.Do(req)
	if err != nil {
		return adoptiumPkg{}, fmt.Errorf("读取镜像目录失败: %v", err)
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if rerr != nil {
		return adoptiumPkg{}, fmt.Errorf("读取镜像目录失败: %v", rerr)
	}
	if resp.StatusCode != http.StatusOK {
		return adoptiumPkg{}, fmt.Errorf("镜像目录返回 HTTP %d: %s", resp.StatusCode, dirURL)
	}
	majorStr := strconv.Itoa(major)
	bestName, bestKey := "", ""
	for _, m := range jreFileRe.FindAllStringSubmatch(string(body), -1) {
		if m[2] != majorStr {
			continue
		}
		name := m[1]
		i := strings.LastIndex(name, "hotspot_")
		if i < 0 {
			continue
		}
		key := name[i+len("hotspot_"):]
		key = strings.TrimSuffix(strings.TrimSuffix(key, ".zip"), ".tar.gz")
		if bestName == "" || compareVerKey(key, bestKey) > 0 {
			bestName, bestKey = name, key
		}
	}
	if bestName == "" {
		return adoptiumPkg{}, fmt.Errorf("镜像 %s 里没有 Java %d 的 JRE 文件", dirURL, major)
	}
	return adoptiumPkg{Name: bestName, Link: dirURL + bestName}, nil
}

// Install 下载并解压 Adoptium Temurin JRE（指定主版本）到托管目录 <root>/java-<major>。
// 已有可用的同主版本时直接复用。
//
// 下载策略（考虑国内网络）：
//  1. 先查 Adoptium API 拿文件名与 SHA-256；
//  2. 国内镜像（清华 TUNA）可达时优先从镜像下载（校验值仍用 API 返回的 SHA-256），失败再走官方链接；
//  3. API 本身不可达时，直接用镜像目录索引页挑最新 JRE 安装（无校验值）。
//
// onProgress 的 phase 为 query / download / verify / extract / done，pct 为 0–100，-1 表示进度不确定。
func Install(ctx context.Context, major int, onProgress func(phase string, pct int)) (Installation, error) {
	if onProgress == nil {
		onProgress = func(string, int) {}
	}
	if major < 8 || major > 30 {
		return Installation{}, fmt.Errorf("不支持的 Java 主版本：%d", major)
	}
	if inst := Managed(major); inst != nil {
		onProgress("done", 100)
		return *inst, nil
	}

	onProgress("query", -1)
	mirror := adoptiumMirror()
	pkg, apiErr := queryAdoptium(ctx, major)
	if apiErr != nil {
		if mirror == "" {
			return Installation{}, apiErr
		}
		mp, derr := pickFromMirrorListing(ctx, mirror, major)
		if derr != nil {
			return Installation{}, fmt.Errorf("%v；镜像回退也失败: %v", apiErr, derr)
		}
		pkg = mp
	}

	archiveExt := ".tar.gz"
	if strings.HasSuffix(strings.ToLower(pkg.Name), ".zip") || pkg.Name == "" && adoptiumOS() == "windows" {
		archiveExt = ".zip"
	}

	root := DefaultRoot()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Installation{}, fmt.Errorf("创建 Java 目录失败: %v", err)
	}
	archive := filepath.Join(root, fmt.Sprintf(".download-java-%d%s", major, archiveExt))

	// 下载源顺序：镜像可达则镜像优先，否则官方链接；一个失败自动换下一个
	var sources []string
	mirrorURL := ""
	if mirror != "" && pkg.Name != "" {
		mirrorURL = fmt.Sprintf("%s/%d/jre/%s/%s/%s", mirror, major, adoptiumArch(), adoptiumOS(), url.PathEscape(pkg.Name))
	}
	if mirrorURL != "" && pkg.Link != "" && pkg.Link != mirrorURL && quickReachable(ctx, mirrorURL) {
		sources = append(sources, mirrorURL)
	}
	if pkg.Link != "" {
		sources = append(sources, pkg.Link)
	}
	if mirrorURL != "" && (len(sources) == 0 || sources[0] != mirrorURL) {
		sources = append(sources, mirrorURL)
	}
	if len(sources) == 0 {
		return Installation{}, fmt.Errorf("没有可用的 Java %d 下载地址", major)
	}
	var dlErr error
	for _, src := range sources {
		_ = os.Remove(archive)
		if err := downloadArchive(ctx, src, archive, func(pct int) { onProgress("download", pct) }); err != nil {
			dlErr = err
			continue
		}
		dlErr = nil
		break
	}
	if dlErr != nil {
		_ = os.Remove(archive)
		return Installation{}, dlErr
	}
	defer os.Remove(archive)

	// 校验：有官方 SHA-256 才校验（API 不可达的镜像直装模式没有校验值）
	onProgress("verify", -1)
	if pkg.Expected != "" {
		got, err := fileSHA256(archive)
		if err != nil {
			return Installation{}, err
		}
		if !strings.EqualFold(got, pkg.Expected) {
			return Installation{}, fmt.Errorf("Java 安装包校验失败（期望 %s，实际 %s）", pkg.Expected, got)
		}
	}

	return finalizeInstall(ctx, archive, archiveExt, major, onProgress)
}

// finalizeInstall 解压安装包并把 JRE 安装到 <root>/java-<major>，返回探测结果。
func finalizeInstall(ctx context.Context, archive, archiveExt string, major int, onProgress func(string, int)) (Installation, error) {
	root := DefaultRoot()
	onProgress("extract", -1)
	tmpDir, err := os.MkdirTemp(root, fmt.Sprintf(".extract-java-%d-", major))
	if err != nil {
		return Installation{}, fmt.Errorf("创建解压目录失败: %v", err)
	}
	defer os.RemoveAll(tmpDir)
	if archiveExt == ".zip" {
		err = extractZip(archive, tmpDir)
	} else {
		err = extractTarGz(archive, tmpDir)
	}
	if err != nil {
		return Installation{}, fmt.Errorf("解压 Java 失败: %v", err)
	}
	home, err := findJavaHome(tmpDir)
	if err != nil {
		return Installation{}, err
	}
	dest := majorDir(major)
	if err := os.RemoveAll(dest); err != nil {
		return Installation{}, fmt.Errorf("清理旧 Java 目录失败: %v", err)
	}
	if err := os.Rename(home, dest); err != nil {
		// 临时目录与目标不在同一卷时退化为复制
		if cerr := copyTree(home, dest); cerr != nil {
			return Installation{}, fmt.Errorf("安装 Java 到 %s 失败: %v", dest, cerr)
		}
	}
	exe := filepath.Join(dest, "bin", javaExeName())
	inst, ok := probe(ctx, exe)
	if !ok {
		return Installation{}, fmt.Errorf("解压后的 Java 无法运行：%s", exe)
	}
	inst.Managed = true
	ResetDetectCache()
	onProgress("done", 100)
	return inst, nil
}

func downloadArchive(ctx context.Context, url, dst string, onProgress func(pct int)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.3")
	resp, err := dlClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载 Java 失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 Java 失败: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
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
			got += int64(n)
			if total > 0 {
				pct := int(got * 100 / total)
				if pct != lastPct && pct%2 == 0 {
					lastPct = pct
					onProgress(pct)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fmt.Errorf("下载 Java 中断: %v", rerr)
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	onProgress(100)
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// safeJoin 把压缩包内的相对路径安全地拼到 dst 下，拒绝越界路径（zip-slip）。
func safeJoin(dst, name string) (string, error) {
	clean := filepath.Clean(dst)
	target := filepath.Join(clean, filepath.FromSlash(strings.TrimLeft(name, "/\\")))
	if target != clean && !strings.HasPrefix(target, clean+string(filepath.Separator)) {
		return "", fmt.Errorf("压缩包包含非法路径：%s", name)
	}
	return target, nil
}

func extractZip(src, dst string) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		target, err := safeJoin(dst, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		if f.Mode()&os.ModeSymlink != 0 {
			link, _ := io.ReadAll(io.LimitReader(rc, 4096))
			_ = rc.Close()
			_ = os.Symlink(string(link), target)
			continue
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o200)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, cerr := io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

func extractTarGz(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}
		target, err := safeJoin(dst, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode).Perm()
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o200)
			if err != nil {
				return err
			}
			_, cerr := io.Copy(out, tr)
			_ = out.Close()
			if cerr != nil {
				return cerr
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			_ = os.Symlink(hdr.Linkname, target)
		}
	}
}

// findJavaHome 在解压目录里找到含 bin/java(.exe) 的那一层目录并返回。
func findJavaHome(root string) (string, error) {
	root = filepath.Clean(root)
	found := ""
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		depth := strings.Count(rel, string(filepath.Separator))
		if d.IsDir() && depth > 6 {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.EqualFold(d.Name(), javaExeName()) {
			return nil
		}
		if strings.EqualFold(filepath.Base(filepath.Dir(path)), "bin") {
			found = filepath.Dir(filepath.Dir(path))
			return io.EOF
		}
		return nil
	})
	if found == "" {
		return "", fmt.Errorf("解压后的 Java 包里没有找到 bin/%s", javaExeName())
	}
	return found, nil
}

// copyTree 递归复制目录（os.Rename 跨卷失败时的退路）。
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			link, lerr := os.Readlink(path)
			if lerr == nil {
				_ = os.Symlink(link, target)
			}
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		in, oerr := os.Open(path)
		if oerr != nil {
			return oerr
		}
		defer in.Close()
		out, cerr := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm()|0o200)
		if cerr != nil {
			return cerr
		}
		_, err = io.Copy(out, in)
		_ = out.Close()
		return err
	})
}
