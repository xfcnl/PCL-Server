package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pcldaemon/internal/javaenv"
	"pcldaemon/internal/registry"
	stypes "pcldaemon/internal/servertypes"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindLaunchArgs(t *testing.T) {
	dir := t.TempDir()
	if got := FindLaunchArgs(dir); got != "" {
		t.Fatalf("空目录应返回空字符串，实际 %q", got)
	}
	name := LaunchArgsFileName()
	forgeOld := filepath.Join(dir, "libraries", "net", "minecraftforge", "forge", "1.20.1-47.4.0", name)
	forgeNew := filepath.Join(dir, "libraries", "net", "minecraftforge", "forge", "1.21.4-54.1.22", name)
	neo := filepath.Join(dir, "libraries", "net", "neoforged", "neoforge", "21.4.161", name)
	now := time.Now()
	for _, f := range []struct {
		p   string
		mod time.Time
	}{
		{forgeOld, now.Add(-3 * time.Hour)},
		{forgeNew, now.Add(-2 * time.Hour)},
		{neo, now.Add(-1 * time.Hour)},
	} {
		writeFile(t, f.p, "--args")
		if err := os.Chtimes(f.p, f.mod, f.mod); err != nil {
			t.Fatal(err)
		}
	}

	// 三种并存：取修改时间最新的（NeoForge）
	wantNeo := filepath.Join("libraries", "net", "neoforged", "neoforge", "21.4.161", name)
	if got := FindLaunchArgs(dir); got != wantNeo {
		t.Errorf("应取最新的 NeoForge 参数文件，实际 %q（期望 %q）", got, wantNeo)
	}
	// 移除 NeoForge 后：Forge 里取更新的 1.21.4
	if err := os.Remove(neo); err != nil {
		t.Fatal(err)
	}
	wantForge := filepath.Join("libraries", "net", "minecraftforge", "forge", "1.21.4-54.1.22", name)
	if got := FindLaunchArgs(dir); got != wantForge {
		t.Errorf("应取最新的 Forge 参数文件，实际 %q（期望 %q）", got, wantForge)
	}
}

func TestStartArgsForgeAndJar(t *testing.T) {
	// 普通类型：-jar server.jar nogui
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "server.jar"), "jar")
	args, err := startArgs(Config{Type: "Paper", Jar: "server.jar", MaxRamMB: 2048, MinRamMB: 512, JvmArgs: "-XX:+UseG1GC"}, dir)
	if err != nil {
		t.Fatalf("Paper startArgs: %v", err)
	}
	want := []string{"-Xmx2048M", "-Xms512M", "-XX:+UseG1GC", "-jar", filepath.Join(dir, "server.jar"), "nogui"}
	if len(args) != len(want) {
		t.Fatalf("args = %v，期望 %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Errorf("args[%d] = %q，期望 %q", i, args[i], want[i])
		}
	}
	// 没有 jar 的 Paper：报错
	if _, err := startArgs(Config{Type: "Paper", Jar: "server.jar", MaxRamMB: 1024, MinRamMB: 512}, t.TempDir()); err == nil {
		t.Error("缺少 server.jar 时应报错")
	}

	// Forge：使用 @libraries/.../win_args.txt（相对路径、正斜杠）+ nogui
	fdir := t.TempDir()
	rel := filepath.Join("libraries", "net", "minecraftforge", "forge", "1.21.4-54.1.22", LaunchArgsFileName())
	writeFile(t, filepath.Join(fdir, rel), "--args")
	args, err = startArgs(Config{Type: "Forge", Jar: "server.jar", LaunchArgs: rel, MaxRamMB: 4096, MinRamMB: 1024, JvmArgs: "-XX:+UseG1GC"}, fdir)
	if err != nil {
		t.Fatalf("Forge startArgs: %v", err)
	}
	if len(args) != 5 || args[3] != "@"+filepath.ToSlash(rel) || args[4] != "nogui" {
		t.Errorf("Forge 启动参数不对: %v", args)
	}
	if args[0] != "-Xmx4096M" || args[1] != "-Xms1024M" || args[2] != "-XX:+UseG1GC" {
		t.Errorf("JVM 参数顺序不对: %v", args)
	}

	// Forge 未记录 LaunchArgs 时：启动时自动查找
	args, err = startArgs(Config{Type: "Forge", MaxRamMB: 2048, MinRamMB: 512}, fdir)
	if err != nil {
		t.Fatalf("Forge 自动查找 startArgs: %v", err)
	}
	if last := args[len(args)-2]; last != "@"+filepath.ToSlash(rel) {
		t.Errorf("自动查找的参数文件不对: %q", last)
	}

	// Forge 既没有参数文件也没有 server.jar：给出明确错误
	if _, err := startArgs(Config{Type: "Forge", MaxRamMB: 2048, MinRamMB: 512}, t.TempDir()); err == nil || !strings.Contains(err.Error(), "启动参数文件") {
		t.Errorf("缺少参数文件时应明确提示，实际: %v", err)
	}
	// LaunchArgs 指向不存在的文件：报错
	if _, err := startArgs(Config{Type: "Forge", LaunchArgs: rel, MaxRamMB: 2048, MinRamMB: 512}, t.TempDir()); err == nil {
		t.Error("LaunchArgs 指向不存在的文件应报错")
	}
}

func TestDownloadInstallerFlow(t *testing.T) {
	root := t.TempDir()
	reg := registry.NewStoreAt(filepath.Join(root, "desktop-servers.json"))
	hub := NewHub(reg)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fake-installer-bytes"))
	}))
	defer srv.Close()

	var gotJava, gotInstaller, gotDir string
	var gotLine string
	oldPick, oldRun := pickJavaFor, runInstallerFunc
	pickJavaFor = func(ctx context.Context, mc string) *javaenv.Installation {
		if mc != "1.21.4" {
			t.Errorf("应按实例 MC 版本选 Java，收到 %q", mc)
		}
		return &javaenv.Installation{Path: `C:\fake\java.exe`, Major: 21, Version: "21.0.5", Vendor: "Eclipse Temurin"}
	}
	runInstallerFunc = func(ctx context.Context, javaExe, installerJar, instDir string, onLine func(string)) error {
		gotJava, gotInstaller, gotDir = javaExe, installerJar, instDir
		if _, err := os.Stat(installerJar); err != nil {
			t.Errorf("运行安装器时安装器文件应已下载到本地: %v", err)
		}
		onLine("Downloading libraries")
		onLine("Extracting files")
		gotLine = "Extracting files"
		argsDir := filepath.Join(instDir, "libraries", "net", "minecraftforge", "forge", "1.21.4-54.1.22")
		if err := os.MkdirAll(argsDir, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(argsDir, LaunchArgsFileName()), []byte("--args"), 0o644)
	}
	defer func() { pickJavaFor, runInstallerFunc = oldPick, oldRun }()

	instDir := filepath.Join(root, "servers", "myforge")
	dl := stypes.Download{URL: srv.URL + "/forge-installer.jar", Installer: true}
	// dir 非空时就是实例目录本身（与 /api/download 的 dir 语义一致）
	hub.downloadInstallerInner(context.Background(), "forge", "1.21.4", "myforge", "latest", dl, instDir, true, false)

	if gotJava != `C:\fake\java.exe` || gotDir != instDir {
		t.Errorf("安装器调用参数不对: java=%q dir=%q", gotJava, gotDir)
	}
	if filepath.Base(gotInstaller) != ".pcl-installer.jar" {
		t.Errorf("安装器落盘文件名 = %q", gotInstaller)
	}
	if _, err := os.Stat(gotInstaller); err == nil {
		t.Error("安装完成后临时安装器应被删除")
	}

	row, err := reg.Find("myforge")
	if err != nil || row == nil {
		t.Fatalf("实例应已注册: row=%v err=%v", row, err)
	}
	if registry.GetStr(row, "Type") != "Forge" || registry.GetStr(row, "McVersion") != "1.21.4" {
		t.Errorf("注册字段不对: type=%q mc=%q", registry.GetStr(row, "Type"), registry.GetStr(row, "McVersion"))
	}
	wantRel := filepath.Join("libraries", "net", "minecraftforge", "forge", "1.21.4-54.1.22", LaunchArgsFileName())
	if got := registry.GetStr(row, "LaunchArgs"); got != wantRel {
		t.Errorf("LaunchArgs = %q，期望 %q", got, wantRel)
	}
	if b, err := os.ReadFile(filepath.Join(instDir, "eula.txt")); err != nil || string(b) != "eula=true\n" {
		t.Errorf("eula.txt 应已按同意写入: %q err=%v", string(b), err)
	}
	// 注册后该实例的启动参数应走 @参数文件
	args, err := startArgs(rowToConfig(row), instDir)
	if err != nil {
		t.Fatalf("注册后的 startArgs: %v", err)
	}
	if got := args[len(args)-2]; got != "@"+filepath.ToSlash(wantRel) || args[len(args)-1] != "nogui" {
		t.Errorf("启动参数不对: %v", args)
	}
	if gotLine != "Extracting files" {
		t.Errorf("安装器输出应逐行回调，最后一行 = %q", gotLine)
	}
}

func TestDownloadInstallerPreconditions(t *testing.T) {
	root := t.TempDir()
	reg := registry.NewStoreAt(filepath.Join(root, "desktop-servers.json"))
	hub := NewHub(reg)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fake-installer-bytes"))
	}))
	defer srv.Close()
	instRoot := filepath.Join(root, "servers")

	// 1) 没有可用的 Java：明确失败，不注册实例
	oldPick, oldRun := pickJavaFor, runInstallerFunc
	ran := false
	pickJavaFor = func(ctx context.Context, mc string) *javaenv.Installation { return nil }
	runInstallerFunc = func(ctx context.Context, javaExe, installerJar, instDir string, onLine func(string)) error {
		ran = true
		return nil
	}
	hub.downloadInstallerInner(context.Background(), "Forge", "1.21.4", "nojava", "latest",
		stypes.Download{URL: srv.URL + "/x.jar", Installer: true}, filepath.Join(instRoot, "nojava"), true, false)
	if ran {
		t.Error("没有 Java 时不应运行安装器")
	}
	if row, _ := reg.Find("nojava"); row != nil {
		t.Error("没有 Java 时不应注册实例")
	}

	// 2) 安装器正常结束但没有生成参数文件（例如旧版 Forge）：失败，不注册实例
	pickJavaFor = func(ctx context.Context, mc string) *javaenv.Installation {
		return &javaenv.Installation{Path: "java", Major: 21, Version: "21.0.5"}
	}
	runInstallerFunc = func(ctx context.Context, javaExe, installerJar, instDir string, onLine func(string)) error {
		return nil
	}
	hub.downloadInstallerInner(context.Background(), "Forge", "1.21.4", "noargs", "latest",
		stypes.Download{URL: srv.URL + "/x.jar", Installer: true}, filepath.Join(instRoot, "noargs"), true, false)
	if row, _ := reg.Find("noargs"); row != nil {
		t.Error("没有启动参数文件时不应注册实例")
	}
	// 临时安装器不应残留
	if _, err := os.Stat(filepath.Join(instRoot, "noargs", ".pcl-installer.jar")); err == nil {
		t.Error("临时安装器应被清理")
	}

	// 3) 安装器返回错误：不注册实例
	runInstallerFunc = func(ctx context.Context, javaExe, installerJar, instDir string, onLine func(string)) error {
		return context.DeadlineExceeded
	}
	hub.downloadInstallerInner(context.Background(), "NeoForge", "1.21.4", "boom", "latest",
		stypes.Download{URL: srv.URL + "/x.jar", Installer: true}, filepath.Join(instRoot, "boom"), true, false)
	if row, _ := reg.Find("boom"); row != nil {
		t.Error("安装器失败时不应注册实例")
	}

	// 4) 安装器下载失败（404）：不注册实例
	pickJavaFor, runInstallerFunc = oldPick, oldRun
	hub.downloadInstallerInner(context.Background(), "Forge", "1.21.4", "dlfail", "latest",
		stypes.Download{URL: srv.URL + "/missing.jar", Installer: true}, filepath.Join(instRoot, "dlfail"), true, false)
	if row, _ := reg.Find("dlfail"); row != nil {
		t.Error("安装器下载失败时不应注册实例")
	}
}
