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
	"os"
	"path/filepath"
	"runtime"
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

func adoptiumArch() string {
	if runtime.GOARCH == "arm64" {
		return "aarch64"
	}
	return runtime.GOARCH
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

// Install 下载并解压 Adoptium Temurin JRE（指定主版本）到托管目录 <root>/java-<major>。
// 已有可用的同主版本时直接复用。onProgress 的 phase 为 query / download / verify / extract / done，
// pct 为 0–100，-1 表示进度不确定。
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

	// 1) 查询 Adoptium 资产
	onProgress("query", -1)
	apiURL := fmt.Sprintf("%s/v3/assets/latest/%d/hotspot?os=%s&architecture=%s&image_type=jre&vendor=eclipse",
		strings.TrimRight(apiBase, "/"), major, adoptiumOS(), adoptiumArch())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return Installation{}, err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.3")
	req.Header.Set("Accept", "application/json")
	resp, err := dlClient.Do(req)
	if err != nil {
		return Installation{}, fmt.Errorf("查询 Adoptium 失败: %v", err)
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if rerr != nil {
		return Installation{}, fmt.Errorf("读取 Adoptium 响应失败: %v", rerr)
	}
	if resp.StatusCode != http.StatusOK {
		return Installation{}, fmt.Errorf("Adoptium 返回 HTTP %d", resp.StatusCode)
	}
	var assets []adoptiumAsset
	if err := json.Unmarshal(body, &assets); err != nil {
		return Installation{}, fmt.Errorf("解析 Adoptium 响应失败: %v", err)
	}
	var pick *adoptiumAsset
	for i := range assets {
		pkg := assets[i].Binary.Package
		if pkg.Link == "" {
			continue
		}
		if pick == nil {
			pick = &assets[i]
		}
		if strings.EqualFold(pkg.ChecksumType, "sha256") {
			pick = &assets[i]
			break
		}
	}
	if pick == nil {
		return Installation{}, fmt.Errorf("Adoptium 没有提供 Java %d 的 JRE 构建（%s/%s）", major, adoptiumOS(), adoptiumArch())
	}
	pkg := pick.Binary.Package

	// 2) 下载到临时文件（带进度与 sha256 校验）
	root := DefaultRoot()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Installation{}, fmt.Errorf("创建 Java 目录失败: %v", err)
	}
	ext := ".tar.gz"
	if strings.HasSuffix(strings.ToLower(pkg.Name), ".zip") || adoptiumOS() == "windows" {
		ext = ".zip"
	}
	archive := filepath.Join(root, fmt.Sprintf(".download-java-%d%s", major, ext))
	_ = os.Remove(archive)
	if err := downloadArchive(ctx, pkg.Link, archive, func(pct int) { onProgress("download", pct) }); err != nil {
		_ = os.Remove(archive)
		return Installation{}, err
	}
	defer os.Remove(archive)

	// 3) 校验
	onProgress("verify", -1)
	if pkg.Checksum != "" && strings.EqualFold(pkg.ChecksumType, "sha256") {
		got, err := fileSHA256(archive)
		if err != nil {
			return Installation{}, err
		}
		if !strings.EqualFold(got, pkg.Checksum) {
			return Installation{}, fmt.Errorf("Java 安装包校验失败（期望 %s，实际 %s）", pkg.Checksum, got)
		}
	}

	// 4) 解压到临时目录，找到含 bin/java 的 home，再移动到 <root>/java-<major>
	onProgress("extract", -1)
	tmpDir, err := os.MkdirTemp(root, fmt.Sprintf(".extract-java-%d-", major))
	if err != nil {
		return Installation{}, fmt.Errorf("创建解压目录失败: %v", err)
	}
	defer os.RemoveAll(tmpDir)
	if ext == ".zip" {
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

	// 5) 探测确认可用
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
