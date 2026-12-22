//go:build windows

// PCL Server 客户端壳：WebView2 加载守护进程的网页界面。
// 单文件模式：双击 pclclient.exe 即可——端口没在听就以 -daemon 参数拉起自身
// 作为守护进程（不打开窗口），再开 WebView2 窗口；首次运行若系统缺 WebView2
// Runtime，会释放内嵌安装包并静默安装。
package main

import (
	"context"
	"embed"
	"flag"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"

	"pcldaemon/internal/app"
)

//go:embed embed/webview2-installer.exe
var webview2FS embed.FS

// daemonMode 为 -daemon 时，本程序作为守护进程运行（不打开窗口），
// 供单文件场景下客户端拉起自身使用。
var (
	daemonMode = flag.Bool("daemon", false, "以守护进程模式运行（不打开窗口）")
	serverAddr = flag.String("addr", "127.0.0.1:8787", "守护进程监听地址")
)

// setDPIAware 把进程标记为 Per-Monitor DPI Aware。
// 必须在任何窗口/WebView2 创建前调用；go-webview2 不做这个设置，缺了它会
// 导致高 DPI 下 WebView2 内容被系统位图拉伸而发糊。
// 失败（老系统不支持该 API）就忽略，退回系统默认缩放。
func setDPIAware() {
	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("SetProcessDpiAwarenessContext")
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4（作为指针即 0xFFFFFFFFFFFFFFFC）。
	proc.Call(^uintptr(3))
}

func main() {
	// 必须在创建任何窗口之前调用：go-webview2 内部不设置 DPI awareness。
	setDPIAware()

	flag.Parse()
	addr := *serverAddr
	baseURL := "http://" + addr

	if *daemonMode {
		// GUI 双击没有控制台，-daemon 的日志落到 exe 目录的 daemon.log，方便排查。
		if f, err := os.OpenFile(exeDirFile("daemon.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			log.SetOutput(f)
		}
		// 以 exe 所在目录为工作目录：daemon.token、config.json、实例目录都落在这里。
		_ = os.Chdir(exeDir())
		if err := app.RunDaemon(context.Background(), addr, "config.json", ""); err != nil {
			log.Fatalf("守护进程退出: %v", err)
		}
		return
	}

	// GUI 版用 -H=windowsgui 编译（无黑框控制台），日志统一落 exe 目录的 client.log。
	if f, err := os.OpenFile(exeDirFile("client.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		log.SetOutput(f)
	}

	// 自动提权：非管理员启动时通过 UAC 以管理员身份重启自身。
	// 托盘图标（Shell_NotifyIconW）在低完整性/普通权限与 explorer 完整性不一致时会被 Windows 拒绝，
	// 提权后托盘才可用；用户取消 UAC 则继续以当前权限运行（关闭时回退「最小化到任务栏」）。
	// 注意：-daemon 模式不做提权（由提权后的客户端拉起，或独立后台运行）。
	if !isAdmin() && relaunchElevated() {
		return
	}

	// 保证守护进程在跑：没起就自动拉起自身 -daemon，然后等页面就绪。
	ensureDaemon(addr)

	// 保证 WebView2 Runtime 在：缺失则释放内嵌安装包并静默安装。
	ensureWebView2()

	// WebView2 数据目录放在程序目录下的 .webview-data。
	// 不用默认目录 %AppData%\pclclient.exe（会被上次崩溃残留的
	// msedgewebview2.exe 锁住，导致 CreateCoreWebView2Controller
	// 返回 0x800700AA / ERROR_BUSY），也不用 %TEMP%（实测写入被拒）。
	dataDir, err := webviewDataDir()
	if err != nil {
		log.Fatalf("准备 WebView2 数据目录失败: %v", err)
	}

	winOpts := webview2.WindowOptions{
		Title:  "PCL Server",
		Width:  1280,
		Height: 800,
		Center: true,
	}
	if st := loadWinState(); st.W >= 320 && st.H >= 240 {
		// 用上次的窗口大小创建，再在 setupClientUI 里恢复位置/最大化
		winOpts.Width = uint(st.W)
		winOpts.Height = uint(st.H)
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:         false,
		AutoFocus:     true,
		DataPath:      dataDir,
		WindowOptions: winOpts,
	})
	if w == nil {
		log.Fatalln("无法加载 WebView2，请确认已安装 WebView2 Runtime。")
	}
	defer w.Destroy()

	// 恢复窗口位置/最大化、挂托盘图标、拦截关闭（询问是否最小化到托盘）、后台检查更新。
	setupClientUI(w, uintptr(w.Window()))

	url := baseURL + "/"
	if token := readToken(); token != "" {
		url += "?token=" + token
	}
	w.Navigate(url)
	w.Run()
	removeTrayIcon(uintptr(w.Window()))
	// 窗口关闭即「退出程序」：请守护进程优雅停止所有实例后退出，
	// 等它退出（端口关闭）再结束客户端，避免留下 pclclient.exe -daemon 进程。
	shutdownDaemon(addr, readToken())
}

// exeDir 返回程序所在目录；定位失败返回当前目录。
func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// exeDirFile 返回程序目录下的指定文件名绝对路径；定位失败返回原名。
func exeDirFile(name string) string {
	exe, err := os.Executable()
	if err != nil {
		return name
	}
	return filepath.Join(filepath.Dir(exe), name)
}

// readToken 读取守护进程生成的令牌文件（exe 同目录）。
func readToken() string {
	b, err := os.ReadFile(exeDirFile("daemon.token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// ensureDaemon 保证守护进程在跑：端口没在听就拉起自身 -daemon
// （独立后台进程，不随客户端退出），并等它就绪。
func ensureDaemon(addr string) {
	if portOpen(addr) {
		return
	}

	exe, err := os.Executable()
	if err != nil {
		log.Printf("定位程序目录失败: %v", err)
		return
	}
	cmd := exec.Command(exe, "-daemon", "-addr", addr)
	cmd.Dir = filepath.Dir(exe)
	// DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP：独立后台进程，不随客户端退出。
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x08000000 | 0x00000200,
	}
	if err := cmd.Start(); err != nil {
		log.Printf("启动守护进程失败: %v", err)
		return
	}

	// 等端口就绪，最多 20 秒（每 100ms 探一次）。
	for i := 0; i < 200; i++ {
		if portOpen(addr) {
			log.Printf("守护进程已就绪")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	log.Printf("守护进程启动较慢，页面可能稍后可用")
}

// hasWebView2 检查系统是否已装 WebView2 Runtime。
// 用官方 GetAvailableCoreWebView2BrowserVersionString（go-webview2 封装），
// 返回非空版本号即已安装（不依赖安装目录探测，运行时可能在非标准路径）。
func hasWebView2() bool {
	ver, err := webviewloader.GetInstalledVersion()
	if err != nil {
		log.Printf("检测 WebView2 Runtime 版本失败: %v", err)
		return false
	}
	log.Printf("WebView2 Runtime 版本: %s", ver)
	return ver != ""
}

// ensureWebView2 确保 WebView2 Runtime 存在；缺失则释放内嵌安装包并静默安装。
func ensureWebView2() {
	if hasWebView2() {
		return
	}
	log.Println("未检测到 WebView2 Runtime，尝试静默安装…")
	data, err := webview2FS.ReadFile("embed/webview2-installer.exe")
	if err != nil {
		log.Printf("读取内嵌安装包失败: %v（请手动安装 WebView2 Runtime）", err)
		return
	}
	tmp := filepath.Join(os.TempDir(), "webview2-runtime-installer.exe")
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		log.Printf("释放 WebView2 安装包失败: %v（请手动安装 WebView2 Runtime）", err)
		return
	}
	defer os.Remove(tmp)
	cmd := exec.Command(tmp, "/silent", "/install")
	if err := cmd.Run(); err != nil {
		log.Printf("WebView2 静默安装失败: %v（请手动安装）", err)
		return
	}
	log.Println("WebView2 Runtime 安装完成")
}

func portOpen(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// webviewDataDir 返回程序目录下的 .webview-data 路径，不存在就建。
func webviewDataDir() (string, error) {
	dir := exeDirFile(".webview-data")
	return dir, os.MkdirAll(dir, 0o755)
}
