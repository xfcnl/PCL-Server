//go:build windows

// PCL Server 客户端壳：WebView2 加载守护进程的网页界面。
// 启动时确保守护进程在跑（没起就拉起同目录 pcldaemon.exe），
// 并读取 daemon.token 拼进访问地址，用户无需手动复制令牌。
package main

import (
	_ "embed"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jchv/go-webview2"
)

const defaultAddr = "127.0.0.1:8787"

func main() {
	addr := defaultAddr
	if v := os.Getenv("PCL_ADDR"); v != "" {
		addr = v
	}
	baseURL := "http://" + addr

	token := readToken()
	url := baseURL + "/"
	if token != "" {
		url += "?token=" + token
	}

	// 保证守护进程在跑：没起就自动拉起 pcldaemon.exe，然后等页面就绪。
	ensureDaemon(addr)

	// WebView2 数据目录放在程序目录下的 .webview-data。
	// 不用默认目录 %AppData%\pclclient.exe（会被上次崩溃残留的
	// msedgewebview2.exe 锁住，导致 CreateCoreWebView2Controller
	// 返回 0x800700AA / ERROR_BUSY），也不用 %TEMP%（实测写入被拒）。
	dataDir, err := webviewDataDir()
	if err != nil {
		log.Fatalf("准备 WebView2 数据目录失败: %v", err)
	}

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  dataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  "PCL Server",
			Width:  1280,
			Height: 800,
			Center: true,
		},
	})
	if w == nil {
		log.Fatalln("无法加载 WebView2，请确认已安装 WebView2 Runtime。")
	}
	defer w.Destroy()

	w.Navigate(url)
	w.Run()
}

// readToken 读取守护进程生成的令牌文件（exe 同目录）。
func readToken() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "daemon.token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// ensureDaemon 保证守护进程在跑：端口没在听就拉起同目录的
// pcldaemon.exe（独立后台进程，不随客户端退出），并等它就绪。
func ensureDaemon(addr string) {
	if portOpen(addr) {
		return
	}

	exe, err := os.Executable()
	if err != nil {
		log.Printf("定位程序目录失败: %v", err)
		return
	}
	daemon := filepath.Join(filepath.Dir(exe), "pcldaemon.exe")
	if _, err := os.Stat(daemon); err != nil {
		log.Printf("未找到 %s，请先手动启动守护进程", daemon)
		return
	}

	cmd := exec.Command(daemon)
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
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(exe), ".webview-data")
	return dir, os.MkdirAll(dir, 0o755)
}
