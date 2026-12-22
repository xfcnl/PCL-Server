// Package backup 提供服务器目录的 zip 备份、列举、保留策略与还原。
// 设计要点：
//   - 备份写入 <实例目录>/backups/，与 .NET 版 Backup.Paths 语义对齐（MVP 用实例目录内）；
//   - 打包时跳过 backups/ 自身、logs/、*.lock（避免锁文件与噪音）；
//   - 还原带 zip-slip 防护，绝不写出实例目录之外。
package backup

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Info 一个备份文件的信息。
type Info struct {
	File     string  `json:"file"`    // 文件名（相对 backups/ 目录）
	SizeMB   float64 `json:"sizeMb"`  // 大小
	Created  string  `json:"created"` // 创建时间
	FullPath string  `json:"-"`       // 完整路径（内部用）
}

// backupsDirName 备份存放子目录。
const backupsDirName = "backups"

// BackupsDir 返回实例的备份目录（自动创建）。
func BackupsDir(srcDir string) string {
	return filepath.Join(srcDir, backupsDirName)
}

// Create 把 srcDir 打包为 zip 并写入其 backups/ 子目录。
// name 为可读标签（如实例名），最终文件名：20060102-150405-<name>.zip。
func Create(ctx context.Context, srcDir, name string) (Info, error) {
	abs, err := filepath.Abs(srcDir)
	if err != nil {
		return Info{}, err
	}
	if _, err := os.Stat(abs); err != nil {
		return Info{}, fmt.Errorf("实例目录不存在: %w", err)
	}
	bdir := BackupsDir(abs)
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		return Info{}, err
	}
	label := sanitize(name)
	// 文件名精确到毫秒；同一毫秒内连续备份（如测试/自动化）会撞名互相覆盖，
	// 发现已存在就追加序号，保证每次备份都落成独立文件。
	base := time.Now().Format("20060102-150405.000")
	file := base + "-" + label + ".zip"
	dst := filepath.Join(bdir, file)
	for i := 2; ; i++ {
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			break
		}
		file = fmt.Sprintf("%s-%d-%s.zip", base, i, label)
		dst = filepath.Join(bdir, file)
	}

	if err := zipDir(ctx, abs, dst); err != nil {
		_ = os.Remove(dst)
		return Info{}, err
	}
	return statInfo(dst)
}

// List 列出实例的备份（新→旧）。
func List(srcDir string) ([]Info, error) {
	bdir := BackupsDir(srcDir)
	entries, err := os.ReadDir(bdir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Info
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			continue
		}
		info, err := statInfo(filepath.Join(bdir, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File > out[j].File })
	return out, nil
}

// Prune 按 keep 数量保留最新备份，返回被删除的文件名。
func Prune(srcDir string, keep int) ([]string, error) {
	if keep <= 0 {
		keep = 10
	}
	list, err := List(srcDir)
	if err != nil {
		return nil, err
	}
	var removed []string
	for i := keep; i < len(list); i++ {
		if err := os.Remove(list[i].FullPath); err == nil {
			removed = append(removed, list[i].File)
		}
	}
	return removed, nil
}

// Restore 把 zip 还原到 srcDir（覆盖同名文件）。
// 安全：拒绝 zip 内的绝对路径与 ".." 上跳（zip-slip）；
// 备份包内的 backups/ 目录内容跳过，避免套娃。
func Restore(ctx context.Context, srcDir, zipFile string) (int, error) {
	abs, err := filepath.Abs(srcDir)
	if err != nil {
		return 0, err
	}
	zpath := zipFile
	if !filepath.IsAbs(zpath) {
		zpath = filepath.Join(BackupsDir(abs), zipFile)
	}
	if err := ensureInside(BackupsDir(abs), zpath); err != nil {
		return 0, err
	}
	r, err := zip.OpenReader(zpath)
	if err != nil {
		return 0, fmt.Errorf("打开备份失败: %w", err)
	}
	defer r.Close()

	count := 0
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		// zip 内路径可能用反斜杠（Windows 打的包，也可能是恶意包）。先统一把 "\" 当分隔符
		// 再校验，否则在非 Windows 上 "..\..\evil" 会被当成普通文件名，绕过 zip-slip 检查。
		name := filepath.FromSlash(strings.ReplaceAll(f.Name, "\\", "/"))
		if strings.HasPrefix(name, backupsDirName+string(filepath.Separator)) ||
			name == backupsDirName || f.FileInfo().IsDir() {
			continue
		}
		target := filepath.Join(abs, name)
		if err := ensureInside(abs, target); err != nil {
			return count, fmt.Errorf("备份内含非法路径 %q: %w", f.Name, err)
		}
		if err := extractFile(f, target); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func extractFile(f *zip.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, rc)
	return err
}

// ensureInside 确认 path 没逃出 root（zip-slip 防护）。
func ensureInside(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("路径越界")
	}
	return nil
}

func zipDir(ctx context.Context, srcDir, dst string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	w := zip.NewWriter(f)
	defer w.Close()

	skipDir := func(rel string) bool {
		return rel == backupsDirName || rel == "logs" || rel == "cache"
	}
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if skipDir(filepath.Dir(rel)) || strings.HasSuffix(rel, ".lock") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Method = zip.Deflate
		hdr.Modified = info.ModTime()
		out, err := w.CreateHeader(hdr)
		if err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(out, src)
		return err
	})
}

func statInfo(path string) (Info, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return Info{}, err
	}
	return Info{
		File:     fi.Name(),
		SizeMB:   float64(fi.Size()) / 1024 / 1024,
		Created:  fi.ModTime().Format("2006-01-02 15:04:05"),
		FullPath: path,
	}, nil
}

var labelReplacer = strings.NewReplacer("\\", "_", "/", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_", " ", "_")

func sanitize(s string) string {
	s = labelReplacer.Replace(strings.TrimSpace(s))
	if s == "" {
		return "backup"
	}
	return s
}
