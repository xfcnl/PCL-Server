//go:build windows

// 客户端壳的托盘、窗口状态记忆与更新检查。
// 纯 Win32 调用（user32 / shell32），不引入第三方托盘库。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	win "golang.org/x/sys/windows"
)

// clientVersion 客户端版本，用于更新检查（与 GitHub Release tag 对比）。
const clientVersion = "v0.2.0-beta.2"

const (
	wmClose         = 0x0010
	wmDestroy       = 0x0002
	wmSize          = 0x0005
	wmMove          = 0x0003
	wmApp           = 0x8000
	trayMsg         = wmApp + 1
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmNull          = 0

	swHide          = 0
	swShowMaximized = 3
	swShow          = 5
	swMinimize      = 6

	sizeRestored  = 0
	sizeMinimized = 1
	sizeMaximized = 2

	swpNoZorder   = 0x0004
	swpNoActivate = 0x0010

	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCxVirtualScreen = 78
	smCyVirtualScreen = 79
	smCxScreen        = 0
	smCyScreen        = 1

	mfString       = 0x0000
	mfSeparator    = 0x0800
	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	nimAdd         = 0
	nimDelete      = 2
	nifMessage     = 1
	nifIcon        = 2
	nifTip         = 4
	idiApplication = 32512

	mbYesNo           = 4
	mbOk              = 0
	mbIconQuestion    = 0x20
	mbIconInformation = 0x40
	idYes             = 6

	idShow        = 1
	idCheckUpdate = 2
	idExit        = 3

	updateAPI = "https://api.github.com/repos/xfcnl/PCL-Server/releases/latest"
)

var (
	user32  = win.NewLazyDLL("user32.dll")
	shell32 = win.NewLazyDLL("shell32.dll")

	pSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	pGetWindowRect       = user32.NewProc("GetWindowRect")
	pIsZoomed            = user32.NewProc("IsZoomed")
	pSetWindowPos        = user32.NewProc("SetWindowPos")
	pShowWindow          = user32.NewProc("ShowWindow")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenuW         = user32.NewProc("AppendMenuW")
	pTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	pDestroyMenu         = user32.NewProc("DestroyMenu")
	pGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	pPostMessageW        = user32.NewProc("PostMessageW")
	pCallWindowProcW     = user32.NewProc("CallWindowProcW")
	pLoadIconW           = user32.NewProc("LoadIconW")
	pMessageBoxW         = user32.NewProc("MessageBoxW")
	pShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	pIsUserAnAdmin       = shell32.NewProc("IsUserAnAdmin")
)

type rect struct{ Left, Top, Right, Bottom int32 }
type point struct{ X, Y int32 }

// notifyIconData 对应 Win32 NOTIFYICONDATAW（x64 布局 976 字节）。
type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

// windowState 上次关闭/隐藏时的窗口位置、大小与最大化状态。
type windowState struct {
	X, Y, W, H int32
	Maximized  bool
}

var (
	winProcCb   uintptr
	origWndProc uintptr
	clientW     webview2.WebView
	exiting     int32
	trayAdded   int32
	curState    windowState
)

// msgBox 弹一个 Win32 消息框，返回按钮 ID。
func msgBox(hwnd uintptr, text, title string, flags uintptr) uintptr {
	t, _ := win.UTF16PtrFromString(text)
	c, _ := win.UTF16PtrFromString(title)
	r, _, _ := pMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
	return r
}

// clientLogf 把客户端关键事件追加到 exe 目录的 client.log，便于排查
// （双击启动没有控制台，log.Printf 看不到）。
func clientLogf(format string, a ...any) {
	f, err := os.OpenFile(exeDirFile("client.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

// setupClientUI 在窗口创建后、消息循环开始前调用：
// 恢复上次窗口状态、挂托盘图标、拦截关闭（询问是否最小化到托盘）、后台检查更新。
func setupClientUI(w webview2.WebView, hwnd uintptr) {
	clientW = w
	restoreWinState(hwnd)
	winProcCb = win.NewCallback(wndProc)
	origWndProc, _, _ = pSetWindowLongPtrW.Call(hwnd, ^uintptr(3), winProcCb)
	clientLogf("setupClientUI hwnd=%x origWndProc=%x", hwnd, origWndProc)
	addTrayIcon(hwnd)
	go checkForUpdate(hwnd, false)
}

// wndProc 窗口子类化过程：托盘回调、窗口状态跟踪、关闭拦截。
func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case trayMsg:
		switch lp {
		case wmLButtonDblClk:
			showMainWindow(hwnd)
		case wmRButtonUp:
			showTrayMenu(hwnd)
		}
		return 0
	case wmSize:
		onSize(hwnd, wp)
	case wmMove:
		onMove(hwnd)
	case wmClose:
		// 用户点 X：弹窗询问是否后台运行（程序内退出时 exiting=1，直接走默认关闭）
		if atomic.LoadInt32(&exiting) == 0 {
			ta := atomic.LoadInt32(&trayAdded)
			clientLogf("WM_CLOSE trayAdded=%d", ta)
			if ta == 1 {
				r := msgBox(hwnd, "是否最小化到托盘？\n\n选「是」隐藏窗口，程序继续后台运行（服务器不会停）；\n选「否」退出程序（会停止守护进程和正在运行的服务器）。", "PCL Server", mbYesNo|mbIconQuestion)
				clientLogf("WM_CLOSE msgBox result=%d", r)
				if r == idYes {
					saveWinState(hwnd)
					_, _, _ = pShowWindow.Call(hwnd, swHide)
					return 0
				}
				atomic.StoreInt32(&exiting, 1)
			} else {
				// 托盘图标没加上（低权限终端启动时 Windows 会拒绝 Shell_NotifyIconW）：
				// 退而求其次，问是否最小化到任务栏继续后台运行。
				r := msgBox(hwnd, "系统托盘不可用（从低权限终端启动时 Windows 会禁止挂托盘，\n从桌面双击 exe 启动就能用托盘）。\n\n是否最小化到任务栏继续后台运行？\n选「是」最小化窗口（服务器继续运行）\n选「否」退出程序（会停止守护进程和正在运行的服务器）", "PCL Server", mbYesNo|mbIconQuestion)
				clientLogf("WM_CLOSE no-tray msgBox result=%d", r)
				if r == idYes {
					saveWinState(hwnd)
					_, _, _ = pShowWindow.Call(hwnd, swMinimize)
					return 0
				}
				atomic.StoreInt32(&exiting, 1)
			}
		}
	case wmDestroy:
		saveWinState(hwnd)
		removeTrayIcon(hwnd)
	}
	r, _, _ := pCallWindowProcW.Call(origWndProc, hwnd, msg, wp, lp)
	return r
}

func windowRect(hwnd uintptr) (rect, bool) {
	var r rect
	ok, _, _ := pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r, ok != 0
}

func isZoomed(hwnd uintptr) bool {
	r, _, _ := pIsZoomed.Call(hwnd)
	return r != 0
}

// onSize 跟踪窗口尺寸：最大化时只记标志，保留最大化前的位置大小。
func onSize(hwnd, wp uintptr) {
	if wp == sizeMinimized {
		return
	}
	if isZoomed(hwnd) {
		curState.Maximized = true
		return
	}
	if r, ok := windowRect(hwnd); ok {
		curState.X, curState.Y = r.Left, r.Top
		curState.W, curState.H = r.Right-r.Left, r.Bottom-r.Top
		curState.Maximized = false
	}
}

// onMove 只在普通状态下更新位置（最大化/最小化时坐标不是恢复坐标）。
func onMove(hwnd uintptr) {
	if isZoomed(hwnd) {
		return
	}
	if r, ok := windowRect(hwnd); ok {
		curState.X, curState.Y = r.Left, r.Top
		curState.W, curState.H = r.Right-r.Left, r.Bottom-r.Top
	}
}

func stateFile() string { return exeDirFile("client-state.json") }

func loadWinState() windowState {
	var st windowState
	if b, err := os.ReadFile(stateFile()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveWinState(hwnd uintptr) {
	// 先按当前窗口刷新一次（隐藏/退出前可能来不及收到 WM_SIZE/WM_MOVE）
	if isZoomed(hwnd) {
		curState.Maximized = true
	} else if r, ok := windowRect(hwnd); ok && r.Right-r.Left >= 200 && r.Bottom-r.Top >= 200 {
		curState.X, curState.Y = r.Left, r.Top
		curState.W, curState.H = r.Right-r.Left, r.Bottom-r.Top
	}
	if curState.W < 200 || curState.H < 200 {
		return
	}
	if b, err := json.Marshal(curState); err == nil {
		_ = os.WriteFile(stateFile(), b, 0o644)
	}
}

// restoreWinState 恢复上次的窗口位置/大小（越界自动拉回屏幕内），并恢复最大化。
func restoreWinState(hwnd uintptr) {
	st := loadWinState()
	if st.W < 200 || st.H < 200 {
		return
	}
	vx := int32(getSM(smXVirtualScreen))
	vy := int32(getSM(smYVirtualScreen))
	vw := int32(getSM(smCxVirtualScreen))
	vh := int32(getSM(smCyVirtualScreen))
	if vw <= 0 || vh <= 0 { // 取不到虚拟屏幕就退回主屏
		vx, vy = 0, 0
		vw, vh = int32(getSM(smCxScreen)), int32(getSM(smCyScreen))
	}
	w, h := st.W, st.H
	if w > vw {
		w = vw
	}
	if h > vh {
		h = vh
	}
	x, y := st.X, st.Y
	if x < vx {
		x = vx
	}
	if y < vy {
		y = vy
	}
	if x+w > vx+vw {
		x = vx + vw - w
	}
	if y+h > vy+vh {
		y = vy + vh - h
	}
	if x < vx {
		x = vx
	}
	if y < vy {
		y = vy
	}
	curState = windowState{X: x, Y: y, W: w, H: h, Maximized: st.Maximized}
	_, _, _ = pSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), uintptr(swpNoZorder|swpNoActivate))
	if st.Maximized {
		_, _, _ = pShowWindow.Call(hwnd, swShowMaximized)
	}
}

func getSM(i uintptr) int {
	r, _, _ := pGetSystemMetrics.Call(i)
	return int(int32(r))
}

func addTrayIcon(hwnd uintptr) {
	var nid notifyIconData
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = trayMsg
	hIcon, _, _ := pLoadIconW.Call(0, idiApplication)
	nid.hIcon = hIcon
	tip := win.StringToUTF16("PCL Server")
	copy(nid.szTip[:len(nid.szTip)-1], tip)
	r, _, e := pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	clientLogf("addTrayIcon Shell_NotifyIconW(NIM_ADD) r=%d icon=%x err=%v", r, hIcon, e)
	if r != 0 {
		atomic.StoreInt32(&trayAdded, 1)
	}
}

func removeTrayIcon(hwnd uintptr) {
	if atomic.LoadInt32(&trayAdded) == 0 {
		return
	}
	var nid notifyIconData
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	_, _, _ = pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	atomic.StoreInt32(&trayAdded, 0)
}

func showMainWindow(hwnd uintptr) {
	_, _, _ = pShowWindow.Call(hwnd, swShow)
	_, _, _ = pSetForegroundWindow.Call(hwnd)
}

func appendMenuItem(hMenu, flags, id uintptr, text string) {
	p, _ := win.UTF16PtrFromString(text)
	_, _, _ = pAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(p)))
}

// showTrayMenu 弹出托盘右键菜单：显示主窗口 / 检查更新 / 退出。
func showTrayMenu(hwnd uintptr) {
	hMenu, _, _ := pCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	appendMenuItem(hMenu, mfString, idShow, "显示主窗口")
	appendMenuItem(hMenu, mfString, idCheckUpdate, "检查更新")
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, idExit, "退出")

	var pt point
	_, _, _ = pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = pSetForegroundWindow.Call(hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(hMenu, uintptr(tpmRightButton|tpmReturnCmd), uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	_, _, _ = pDestroyMenu.Call(hMenu)
	_, _, _ = pPostMessageW.Call(hwnd, wmNull, 0, 0)

	switch cmd {
	case idShow:
		showMainWindow(hwnd)
	case idCheckUpdate:
		go checkForUpdate(hwnd, true)
	case idExit:
		exitApp()
	}
}

// exitApp 真正退出客户端（托盘「退出」）。
func exitApp() {
	atomic.StoreInt32(&exiting, 1)
	if clientW != nil {
		clientW.Destroy()
	}
}

// shutdownDaemon 退出程序时请求本机守护进程优雅停止所有实例并退出，
// 等端口关闭（最多 30 秒）再返回；连不上或没有令牌就跳过。
func shutdownDaemon(addr, token string) {
	if token == "" {
		return
	}
	cli := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/api/shutdown", nil)
	if err != nil {
		return
	}
	req.Header.Set("X-PCL-Token", token)
	resp, err := cli.Do(req)
	if err != nil {
		clientLogf("shutdown daemon: %v", err)
		return
	}
	resp.Body.Close()
	clientLogf("shutdown daemon: 已请求守护进程退出，等待端口关闭…")
	for i := 0; i < 300; i++ {
		if !portOpen(addr) {
			clientLogf("shutdown daemon: 守护进程已退出")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	clientLogf("shutdown daemon: 等待 30 秒守护进程仍未退出（可能还有实例在保存）")
}

// checkForUpdate 请求 GitHub Release API 对比版本；manual=true 时无更新也弹提示。
func checkForUpdate(hwnd uintptr, manual bool) {
	cli := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest(http.MethodGet, updateAPI, nil)
	if err != nil {
		if manual {
			msgBox(hwnd, "检查更新失败："+err.Error(), "PCL Server 更新", mbOk|mbIconInformation)
		}
		return
	}
	req.Header.Set("User-Agent", "pclclient/"+clientVersion)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := cli.Do(req)
	if err != nil {
		if manual {
			msgBox(hwnd, "检查更新失败："+err.Error(), "PCL Server 更新", mbOk|mbIconInformation)
		}
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if manual {
			msgBox(hwnd, fmt.Sprintf("检查更新失败：GitHub 返回 HTTP %d", resp.StatusCode), "PCL Server 更新", mbOk|mbIconInformation)
		}
		return
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil || rel.TagName == "" {
		if manual {
			msgBox(hwnd, "检查更新失败：返回内容无法解析", "PCL Server 更新", mbOk|mbIconInformation)
		}
		return
	}
	if newerVersion(rel.TagName, clientVersion) {
		r := msgBox(hwnd, fmt.Sprintf("发现新版本 %s（当前 %s）\n\n是否打开下载页面？", rel.TagName, clientVersion), "PCL Server 更新", mbYesNo|mbIconQuestion)
		if r == idYes {
			openURL(rel.HTMLURL)
		}
		return
	}
	if manual {
		msgBox(hwnd, "当前已是最新版本："+clientVersion, "PCL Server 更新", mbOk|mbIconInformation)
	}
}

func openURL(u string) {
	if u == "" {
		return
	}
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}

// splitVersion 把 "v0.2.0-beta.2" 拆成数字段与预发布后缀。
func splitVersion(v string) ([]int, string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	pre := ""
	if i := strings.Index(v, "-"); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	var nums []int
	for _, p := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(p)
		nums = append(nums, n)
	}
	return nums, pre
}

// newerVersion 判断 latest 是否比 current 新（简单语义版本比较）。
func newerVersion(latest, current string) bool {
	ln, lp := splitVersion(latest)
	cn, cp := splitVersion(current)
	n := len(ln)
	if len(cn) > n {
		n = len(cn)
	}
	for i := 0; i < n; i++ {
		a, b := 0, 0
		if i < len(ln) {
			a = ln[i]
		}
		if i < len(cn) {
			b = cn[i]
		}
		if a != b {
			return a > b
		}
	}
	if lp == cp {
		return false
	}
	if lp == "" {
		return true // 最新是正式版，当前是预发布版
	}
	if cp == "" {
		return false
	}
	return lp > cp
}

// isAdmin 当前进程是否以管理员（高完整性）身份运行。
func isAdmin() bool {
	r, _, _ := pIsUserAnAdmin.Call()
	return r != 0
}

// relaunchElevated 通过 UAC 以管理员身份重新启动自身，成功返回 true（调用方应退出当前进程）。
// 托盘图标（Shell_NotifyIconW）在低完整性/普通权限与 explorer 完整性不一致时会被拒绝，
// 提权后即可正常挂托盘。用户取消 UAC 时返回 false，调用方继续以当前权限运行（托盘不可用会回退最小化到任务栏）。
func relaunchElevated() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	verb, _ := win.UTF16PtrFromString("runas")
	file, _ := win.UTF16PtrFromString(exe)
	params, _ := win.UTF16PtrFromString(strings.Join(os.Args[1:], " "))
	cwd, _ := win.UTF16PtrFromString(filepath.Dir(exe))
	clientLogf("启动：当前非管理员，请求 UAC 以管理员身份重启")
	if err := win.ShellExecute(0, verb, file, params, cwd, 1); err != nil {
		clientLogf("提权失败（用户取消 UAC 或无权限）：%v", err)
		return false
	}
	clientLogf("已请求提权重启，当前进程退出")
	return true
}
