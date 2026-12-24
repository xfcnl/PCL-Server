package daemon

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Forge / NeoForge（1.17+）没有可直接 `-jar` 的服务端：官方提供的是安装器（installer jar），
// 需要先运行 `java -jar installer.jar --installServer`，由它下载依赖库并生成启动参数文件
// （libraries/.../win_args.txt 或 unix_args.txt），启动时通过 `@参数文件` 进入游戏。

// IsInstallerType 判断服务端类型是否需要「安装器流程」。
func IsInstallerType(serverType string) bool {
	switch strings.ToLower(strings.TrimSpace(serverType)) {
	case "forge", "neoforge":
		return true
	}
	return false
}

// CanonicalServerType 把请求里的类型名规范成注册表使用的写法。
func CanonicalServerType(serverType string) string {
	switch strings.ToLower(strings.TrimSpace(serverType)) {
	case "vanilla":
		return "Vanilla"
	case "paper":
		return "Paper"
	case "purpur":
		return "Purpur"
	case "fabric":
		return "Fabric"
	case "forge":
		return "Forge"
	case "neoforge":
		return "NeoForge"
	}
	return strings.TrimSpace(serverType)
}

// LaunchArgsFileName 当前平台下 Forge / NeoForge 生成的参数文件名。
func LaunchArgsFileName() string {
	if runtime.GOOS == "windows" {
		return "win_args.txt"
	}
	return "unix_args.txt"
}

// runInstallerFunc 实际执行安装器的函数；测试可替换。
var runInstallerFunc = runInstallerExec

// RunServerInstaller 运行 Forge / NeoForge 安装器：
// `java -jar <installerJar> --installServer`（工作目录 instDir），安装器输出逐行回调给 onLine。
func RunServerInstaller(ctx context.Context, javaExe, installerJar, instDir string, onLine func(string)) error {
	if onLine == nil {
		onLine = func(string) {}
	}
	return runInstallerFunc(ctx, javaExe, installerJar, instDir, onLine)
}

func runInstallerExec(ctx context.Context, javaExe, installerJar, instDir string, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, javaExe, "-jar", installerJar, "--installServer")
	cmd.Dir = instDir
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		return fmt.Errorf("启动安装器失败: %w", err)
	}
	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if strings.TrimSpace(line) != "" {
				onLine(line)
			}
		}
		_, _ = io.Copy(io.Discard, pr)
	}()
	werr := cmd.Wait()
	_ = pw.Close()
	<-scanDone
	if werr != nil {
		return fmt.Errorf("安装器执行失败: %w", werr)
	}
	return nil
}

// FindLaunchArgs 在实例目录里查找 Forge / NeoForge 生成的启动参数文件，返回相对实例目录的路径。
// 支持两种布局：
//
//	libraries/net/minecraftforge/forge/<ver>/win_args.txt   （Forge）
//	libraries/net/neoforged/neoforge/<ver>/win_args.txt     （NeoForge）
//
// Linux / macOS 下对应文件名为 unix_args.txt。存在多个（原地升级过）时取修改时间最新的。
// 找不到返回空字符串。
func FindLaunchArgs(instDir string) string {
	name := LaunchArgsFileName()
	patterns := []string{
		filepath.Join(instDir, "libraries", "net", "minecraftforge", "forge", "*", name),
		filepath.Join(instDir, "libraries", "net", "neoforged", "neoforge", "*", name),
	}
	var found []string
	seen := map[string]bool{}
	for _, p := range patterns {
		matches, _ := filepath.Glob(p)
		for _, m := range matches {
			key := strings.ToLower(m)
			if seen[key] {
				continue
			}
			seen[key] = true
			if st, err := os.Stat(m); err == nil && !st.IsDir() {
				found = append(found, m)
			}
		}
	}
	if len(found) == 0 {
		return ""
	}
	sort.Slice(found, func(i, j int) bool {
		fi, _ := os.Stat(found[i])
		fj, _ := os.Stat(found[j])
		if fi != nil && fj != nil && !fi.ModTime().Equal(fj.ModTime()) {
			return fi.ModTime().After(fj.ModTime())
		}
		return found[i] > found[j]
	})
	if rel, err := filepath.Rel(instDir, found[0]); err == nil {
		return rel
	}
	return found[0]
}
