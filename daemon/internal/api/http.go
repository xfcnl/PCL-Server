// Package api 提供 HTTP 接口与 SSE 日志流，静态资源由 embed 内嵌。
// 所有接口都需要访问令牌（query ?token= 或 X-PCL-Token 头）。
// 多实例：实例级接口通过 ?server=（GET）或 body.server（POST）指定实例。
package api

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pcldaemon/internal/backup"
	"pcldaemon/internal/daemon"
	"pcldaemon/internal/registry"
	stypes "pcldaemon/internal/servertypes"
)

//go:embed web
var webFS embed.FS

// Server 组装路由并监听。
type Server struct {
	hub   *daemon.Hub
	mux   *http.ServeMux
	srv   *http.Server
	addr  string
	token string
}

// New 创建 HTTP 服务。addr 为空默认 127.0.0.1:8787；token 非空时启用鉴权。
func New(hub *daemon.Hub, addr, token string) *Server {
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	s := &Server{hub: hub, addr: addr, token: token, mux: http.NewServeMux()}
	s.mux.HandleFunc("/api/instances", s.handleInstances)
	s.mux.HandleFunc("/api/status", s.handleStatus)
	s.mux.HandleFunc("/api/start", s.handleStart)
	s.mux.HandleFunc("/api/stop", s.handleStop)
	s.mux.HandleFunc("/api/logs", s.handleLogs)
	s.mux.HandleFunc("/api/command", s.handleCommand)
	s.mux.HandleFunc("/api/config", s.handleConfig)
	s.mux.HandleFunc("/api/properties", s.handleProperties)
	s.mux.HandleFunc("/api/versions", s.handleVersions)
	s.mux.HandleFunc("/api/download", s.handleDownload)
	s.mux.HandleFunc("/api/backups", s.handleBackups)
	s.mux.HandleFunc("/api/backup", s.handleBackup)
	s.mux.HandleFunc("/api/restore", s.handleRestore)
	s.mux.HandleFunc("/api/shutdown", s.handleShutdown)
	s.mux.HandleFunc("/api/mods/search", s.handleModsSearch)
	s.mux.HandleFunc("/api/mods/versions", s.handleModsVersions)
	s.mux.HandleFunc("/api/mods/list", s.handleModsList)
	s.mux.HandleFunc("/api/mods/install", s.handleModsInstall)
	s.mux.HandleFunc("/api/mods/toggle", s.handleModsToggle)
	s.mux.HandleFunc("/api/mods/remove", s.handleModsRemove)
	s.mux.HandleFunc("/api/java", s.handleJava)
	s.mux.HandleFunc("/api/java/install", s.handleJavaInstall)

	return s
}

// buildMux 组装最终路由：/api/* 走鉴权+请求日志，其余走静态（no-cache，
// 前端随 daemon 内嵌更新，浏览器拿旧 app.js 会出各种灵异问题）。
func buildMux(s *Server) http.Handler {
	srvMux := http.NewServeMux()
	srvMux.Handle("/api/", s.requestLogger(s.auth(s.mux)))
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("embed 静态资源失败: %v", err)
	}
	srvMux.Handle("/", noCache(s.auth(http.StripPrefix("/", http.FileServer(http.FS(sub))))))
	return srvMux
}

// Listen 阻塞监听，收到 ctx 取消时优雅关闭。
func (s *Server) Listen(ctx context.Context) error {
	s.srv = &http.Server{Addr: s.addr, Handler: buildMux(s)}
	errCh := make(chan error, 1)
	go func() { errCh <- s.srv.ListenAndServe() }()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return s.srv.Shutdown(shctx)
	}
}

// noCache 静态资源中间件：禁止浏览器缓存前端文件。
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		next.ServeHTTP(w, r)
	})
}

// requestLogger 记录 API 请求（方法+路径），写入 daemon.log 方便远程诊断。
func (s *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("[http] %s %s", r.Method, r.URL.RequestURI())
		next.ServeHTTP(w, r)
	})
}

// auth 鉴权中间件：令牌可通过 ?token= 查询参数或 X-PCL-Token 头提供。
// 令牌是秘密，跨站页面拿不到，因此同时阻断了 CSRF 与未授权访问；
// SSE（EventSource）无法带自定义头，靠查询参数放行。
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.token != "" && !s.authorized(r) {
			// 页面请求返回引导页，API 请求返回 401 JSON。
			if strings.HasPrefix(r.URL.Path, "/api/") {
				s.writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "缺少或错误的访问令牌，请使用守护进程日志中打印的完整地址"})
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>需要令牌</title>
<div style="font-family:sans-serif;max-width:32rem;margin:15vh auto;color:#444">
<h2>需要访问令牌</h2>
<p>请使用守护进程启动日志中打印的<b>完整地址</b>（含 ?token=…）访问本面板。</p>
<p style="color:#888">令牌保存在守护进程目录的 daemon.token 中。</p>
</div>`)
			return
		}
		// 通过 URL token 鉴权成功时种下 cookie，后续静态资源请求自动放行
		if s.token != "" && r.URL.Query().Get("token") == s.token {
			s.setTokenCookie(w)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authorized(r *http.Request) bool {
	if r.Header.Get("X-PCL-Token") == s.token {
		return true
	}
	if auth := r.Header.Get("Authorization"); strings.TrimPrefix(auth, "Bearer ") == s.token && auth != "" {
		return true
	}
	// 浏览器加载静态资源（/style.css 等）不会带 URL 里的 token，
	// 首次带 token 访问页面时会种下 HttpOnly + SameSite=Strict 的 cookie，
	// 之后靠 cookie 放行（Strict 阻止跨站请求携带，不影响 CSRF 防护）。
	if c, err := r.Cookie(cookieName); err == nil && c.Value == s.token {
		return true
	}
	return r.URL.Query().Get("token") == s.token
}

const cookieName = "pcl_token"

// setTokenCookie 首次带 token 访问时种下会话 cookie。
func (s *Server) setTokenCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    s.token,
		Path:     "/",
		MaxAge:   30 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// findCtx 解析请求中的实例：query server 或 body.server / form。
func (s *Server) findCtx(r *http.Request, body map[string]any) (row map[string]any, mgr *daemon.Manager, errStr string) {
	server := r.URL.Query().Get("server")
	if server == "" && body != nil {
		server, _ = body["server"].(string)
	}
	if server == "" {
		return nil, nil, "缺少实例标识（server 参数，用名称或 ID；可用 /api/instances 查看）"
	}
	row, err := s.hub.Find(server)
	if err != nil {
		return nil, nil, "读取注册表失败: " + err.Error()
	}
	if row == nil {
		return nil, nil, fmt.Sprintf("找不到实例「%s」", server)
	}
	return row, s.hub.ManagerFor(row), ""
}

// ---------- 实例列表与状态 ----------

func (s *Server) handleInstances(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	list, err := s.hub.List()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	busy, text := s.hub.DownloadStatus()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": "true", "instances": list,
		"downloadBusy": busy, "downloadText": text,
	})
}

type statusResp struct {
	Status       string `json:"status"`
	Pid          int    `json:"pid"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Version      string `json:"version"`
	Directory    string `json:"directory"`
	JavaPath     string `json:"javaPath"`
	JvmArgs      string `json:"jvmArgs"`
	MaxRamMB     int    `json:"maxRamMb"`
	MinRamMB     int    `json:"minRamMb"`
	Eula         string `json:"eula"`
	DownloadBusy bool   `json:"downloadBusy"`
	DownloadText string `json:"downloadText,omitempty"`
	ModBusy      bool   `json:"modBusy"`
	ModText      string `json:"modText,omitempty"`
	// 资源监控：Stats 仅在实例运行且采样成功时出现；Players 始终为数组（可能为空）
	Stats       *daemon.ProcessStats `json:"stats,omitempty"`
	Players     []string             `json:"players"`
	PlayerCount int                  `json:"playerCount"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	row, mgr, errStr := s.findCtx(r, nil)
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	busy, text := s.hub.DownloadStatus()
	modBusy, modText := mgr.ModDownloadStatus()
	stats := mgr.Stats()
	players := mgr.Players()
	s.writeJSON(w, http.StatusOK, statusResp{
		Status:       string(mgr.Status()),
		Pid:          mgr.Pid(),
		ID:           registry.GetStr(row, "Id"),
		Name:         registry.GetStr(row, "Name"),
		Type:         registry.GetStr(row, "Type"),
		Version:      registry.GetStr(row, "McVersion"),
		Directory:    registry.GetStr(row, "Directory"),
		JavaPath:     registry.GetStr(row, "JavaPath", "auto"),
		JvmArgs:      registry.GetStr(row, "JvmArgs"),
		MaxRamMB:     registry.GetInt(row, "MaxMemory", 2048),
		MinRamMB:     registry.GetInt(row, "MinMemory", 512),
		Eula:         mgr.EulaState(),
		DownloadBusy: busy,
		DownloadText: text,
		ModBusy:      modBusy,
		ModText:      modText,
		Stats:        stats,
		Players:      players,
		PlayerCount:  len(players),
	})
}

// ---------- 启停与控制台 ----------

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Server     string `json:"server"`
		AcceptEula bool   `json:"acceptEula"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	_, mgr, errStr := s.findCtx(r, map[string]any{"server": body.Server})
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	// 注意：传 context.Background() 而非 r.Context()，HTTP 断开不应杀掉服务器进程。
	if err := mgr.Start(context.Background(), body.AcceptEula); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Server string `json:"server"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	_, mgr, errStr := s.findCtx(r, map[string]any{"server": body.Server})
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	if err := mgr.Stop(); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Server  string `json:"server"`
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	_, mgr, errStr := s.findCtx(r, map[string]any{"server": body.Server})
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	if err := mgr.SendCommand(body.Command); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

// handleLogs 以 SSE 推送实时日志。先发 history 事件（最近日志），再逐行推送。
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	_, mgr, errStr := s.findCtx(r, nil)
	if errStr != "" {
		http.Error(w, errStr, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	fmt.Fprintf(w, "event: history\ndata: %q\n\n", mgr.Tail())
	fl.Flush()

	ch, cancel := mgr.Subscribe()
	defer cancel()

	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case line, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "data: %q\n\n", string(line))
			fl.Flush()
		case <-ping.C:
			fmt.Fprintf(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

// ---------- 配置 ----------

// handleConfig：GET 返回实例配置；POST 更新（写注册表，重启生效）。
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		row, _, errStr := s.findCtx(r, nil)
		if errStr != "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"ok": "true",
			"config": map[string]any{
				"name":      registry.GetStr(row, "Name"),
				"type":      registry.GetStr(row, "Type"),
				"version":   registry.GetStr(row, "McVersion"),
				"javaPath":  registry.GetStr(row, "JavaPath", "auto"),
				"jvmArgs":   registry.GetStr(row, "JvmArgs"),
				"maxRamMb":  registry.GetInt(row, "MaxMemory", 2048),
				"minRamMb":  registry.GetInt(row, "MinMemory", 512),
				"serverDir": registry.GetStr(row, "Directory"),
			},
		})
	case http.MethodPost:
		var body struct {
			Server   string `json:"server"`
			Name     string `json:"name"`
			JavaPath string `json:"javaPath"`
			JvmArgs  string `json:"jvmArgs"`
			MaxRamMb int    `json:"maxRamMb"`
			MinRamMb int    `json:"minRamMb"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
			return
		}
		name, err := s.hub.UpdateSettings(body.Server, body.MaxRamMb, body.MinRamMb, body.JvmArgs, body.JavaPath, body.Name)
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "name": name})
	default:
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// handleProperties：GET 读取 server.properties；POST 写回。
func (s *Server) handleProperties(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
			return
		}
	}
	_, mgr, errStr := s.findCtx(r, body)
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	switch r.Method {
	case http.MethodGet:
		props, err := mgr.Properties()
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "properties": props})
	case http.MethodPost:
		props, _ := findCtxBody[[]daemon.Prop](body, "properties")
		if err := mgr.SaveProperties(props); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	default:
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// findCtxBody 从已解码的 body map 里取字段并重新序列化为目标类型。
func findCtxBody[T any](m map[string]any, key string) (T, bool) {
	var out T
	v, ok := m[key]
	if !ok {
		return out, false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return out, false
	}
	err = json.Unmarshal(b, &out)
	return out, err == nil
}

// ---------- 版本与下载 ----------

// handleVersions 返回版本分组列表。?type= 指定服务端类型（默认 Vanilla）。
// Vanilla 走官方清单+镜像回退（10 分钟缓存）；Paper/Purpur/Fabric 走各自官方源。
func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	stype := r.URL.Query().Get("type")
	if stype == "" || strings.EqualFold(stype, "Vanilla") {
		groups, err := s.hub.VersionGroups(ctx)
		if err != nil {
			s.writeJSON(w, http.StatusBadGateway, map[string]string{"ok": "false", "error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "type": "Vanilla", "groups": groups})
		return
	}
	if !stypes.Supported(stype) {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "类型 " + stype + " 暂不支持，可用 Vanilla / Paper / Purpur / Fabric / Forge / NeoForge"})
		return
	}
	groups, err := stypes.ListVersions(ctx, stype)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "type": stype, "groups": groups})
}

// handleDownload 启动 Vanilla 服务端下载任务并注册为新实例（异步，进度见日志流）。
// 须显式同意 Minecraft EULA（agreeEula=true），不会代用户签约。
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Type      string `json:"type"`
		Version   string `json:"version"`
		Name      string `json:"name"`
		Build     string `json:"build"`
		Dir       string `json:"dir"`
		AgreeEula bool   `json:"agreeEula"`
		AutoStart bool   `json:"autoStart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	body.Type = strings.TrimSpace(body.Type)
	body.Version = strings.TrimSpace(body.Version)
	body.Dir = strings.TrimSpace(body.Dir)
	if body.Type == "" {
		body.Type = "Vanilla"
	}
	if body.Version == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "版本号为空"})
		return
	}
	if !stypes.Supported(body.Type) {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "类型 " + body.Type + " 暂不支持"})
		return
	}
	if body.Dir != "" && !filepath.IsAbs(body.Dir) {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "安装目录必须是绝对路径（例如 D:\\servers\\my-server）"})
		return
	}
	if !body.AgreeEula {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请先勾选同意 Minecraft EULA"})
		return
	}
	if err := s.hub.BeginDownload(); err != nil {
		s.writeJSON(w, http.StatusConflict, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	go func() {
		defer cancel()
		s.hub.DownloadTyped(ctx, body.Type, body.Version, strings.TrimSpace(body.Name), strings.TrimSpace(body.Build), body.Dir, body.AgreeEula, body.AutoStart)
	}()
	s.writeJSON(w, http.StatusAccepted, map[string]string{"ok": "true"})
}

// ---------- 备份 ----------

// handleBackups 列出实例备份（新→旧）。
func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	_, mgr, errStr := s.findCtx(r, nil)
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	list, err := backup.List(instanceDir(mgr))
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	if list == nil {
		list = []backup.Info{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "backups": list})
}

// handleBackup 立即备份。运行中会先 save-off + save-all flush，完成后再 save-on。
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Server string `json:"server"`
		Name   string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	_, mgr, errStr := s.findCtx(r, map[string]any{"server": body.Server})
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	dir := instanceDir(mgr)
	running := mgr.Status() == daemon.StatusRunning
	if running {
		// 防止备份到写到一半的区域文件（AGENTS.md 坑位表）
		_ = mgr.SendCommand("save-off")
		_ = mgr.SendCommand("save-all flush")
		time.Sleep(3 * time.Second)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	info, err := backup.Create(ctx, dir, body.Name)
	cancel()
	if running {
		_ = mgr.SendCommand("save-on")
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	removed, _ := backup.Prune(dir, 10)
	if len(removed) > 0 {
		mgr.LogLinef("[备份] 已按保留策略清理 %d 个旧备份", len(removed))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "backup": info})
}

// handleRestore 从备份还原。要求该实例停止；还原前自动做一次保护性备份。
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Server  string `json:"server"`
		File    string `json:"file"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	_, mgr, errStr := s.findCtx(r, map[string]any{"server": body.Server})
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	if mgr.Status() != daemon.StatusStopped {
		s.writeJSON(w, http.StatusConflict, map[string]string{"ok": "false", "error": "实例运行中，请先停止再还原备份"})
		return
	}
	if !body.Confirm {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "还原会覆盖当前世界文件，确认请传 confirm=true（会自动先做保护性备份）"})
		return
	}
	dir := instanceDir(mgr)
	if _, err := backup.Create(r.Context(), dir, "pre-restore"); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"ok": "false", "error": "保护性备份失败: " + err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	count, err := backup.Restore(ctx, dir, body.File)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "restored": count})
}

// ---------- 模组（Modrinth） ----------

// 模组相关的外部查询。包级变量，便于测试替换为固定数据。
var (
	modSearch          = daemon.SearchMods
	modProjectVersions = daemon.ProjectVersions
)

// handleModsSearch 搜索 Modrinth 上的模组或插件。
// GET /api/mods/search?q=&mc=&index=&limit=&offset=&server=&type=
// 带 server 时按实例类型决定搜模组（Fabric/Forge/NeoForge）还是插件（Paper/Purpur/Folia），
// 并默认用实例的 MC 版本过滤；不带 server 时用 type 参数（默认 mod）。
func (s *Server) handleModsSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	query := r.URL.Query()
	q := query.Get("q")
	if strings.TrimSpace(q) == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "搜索关键词为空"})
		return
	}
	limit := 30
	if n, err := strconv.Atoi(query.Get("limit")); err == nil && n > 0 && n <= 50 {
		limit = n
	}
	offset := 0
	if n, err := strconv.Atoi(query.Get("offset")); err == nil && n >= 0 {
		offset = n
	}
	projectType := strings.ToLower(strings.TrimSpace(query.Get("type")))
	mc := strings.TrimSpace(query.Get("mc"))
	if server := strings.TrimSpace(query.Get("server")); server != "" {
		_, mgr, errStr := s.findCtx(r, map[string]any{"server": server})
		if errStr != "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
			return
		}
		kind, _, ok := mgr.Kind()
		if !ok {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": fmt.Sprintf("实例类型 %s 不支持模组 / 插件管理", mgr.Config().Type)})
			return
		}
		projectType = kind
		if mc == "" {
			mc = mgr.MCVersion()
		}
	}
	if projectType == "" {
		projectType = daemon.KindMod
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	hits, total, err := modSearch(ctx, q, mc, projectType, query.Get("index"), limit, offset)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "hits": hits, "total": total, "type": projectType})
}

// handleModsVersions 返回指定模组 / 插件对当前实例可用的版本列表。
// GET /api/mods/versions?project_id=&server=
// 带 server 时按实例的 MC 版本与加载器过滤，避免把不匹配的版本装进实例。
func (s *Server) handleModsVersions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	if projectID == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "project_id 为空"})
		return
	}
	// 先校验实例（本地操作，不发网络请求），再拉取版本并过滤
	var filterMC string
	var filterLoaders []string
	if server := strings.TrimSpace(r.URL.Query().Get("server")); server != "" {
		_, mgr, errStr := s.findCtx(r, map[string]any{"server": server})
		if errStr != "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
			return
		}
		_, loaders, ok := mgr.Kind()
		if !ok {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": fmt.Sprintf("实例类型 %s 不支持模组 / 插件管理", mgr.Config().Type)})
			return
		}
		filterMC, filterLoaders = mgr.MCVersion(), loaders
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	versions, err := modProjectVersions(ctx, projectID)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	if filterLoaders != nil {
		versions = daemon.FilterVersionsFor(versions, filterMC, filterLoaders)
	}
	if versions == nil {
		versions = []daemon.ModVersion{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "versions": versions})
}

// handleModsList 返回实例已装模组列表。GET /api/mods/list?server=
func (s *Server) handleModsList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	_, mgr, errStr := s.findCtx(r, nil)
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	mods, err := mgr.ListMods()
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	if mods == nil {
		mods = []daemon.ModFile{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "mods": mods})
}

// handleModsInstall 安装模组（异步）。POST /api/mods/install {"server","project_id","version_id"}
func (s *Server) handleModsInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Server    string `json:"server"`
		ProjectID string `json:"project_id"`
		VersionID string `json:"version_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	_, mgr, errStr := s.findCtx(r, map[string]any{"server": body.Server})
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	body.ProjectID = strings.TrimSpace(body.ProjectID)
	body.VersionID = strings.TrimSpace(body.VersionID)
	if body.ProjectID == "" || body.VersionID == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "project_id / version_id 不能为空"})
		return
	}
	if !mgr.TryBeginModInstall() {
		s.writeJSON(w, http.StatusConflict, map[string]string{"ok": "false", "error": "已有模组安装任务进行中"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	go func() {
		defer cancel()
		mgr.InstallMod(ctx, body.ProjectID, body.VersionID)
	}()
	s.writeJSON(w, http.StatusAccepted, map[string]string{"ok": "true"})
}

// handleModsToggle 启用/禁用模组。POST /api/mods/toggle {"server","file"}
func (s *Server) handleModsToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Server string `json:"server"`
		File   string `json:"file"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	_, mgr, errStr := s.findCtx(r, map[string]any{"server": body.Server})
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	enabled, err := mgr.ToggleMod(body.File)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "enabled": enabled})
}

// handleModsRemove 删除模组。POST /api/mods/remove {"server","file"}
func (s *Server) handleModsRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Server string `json:"server"`
		File   string `json:"file"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	_, mgr, errStr := s.findCtx(r, map[string]any{"server": body.Server})
	if errStr != "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": errStr})
		return
	}
	if err := mgr.RemoveMod(body.File); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

// ---------- Java 环境 ----------

// handleJava 返回检测到的 Java 列表；带 server 时附带该实例需要的 Java 版本与自动匹配结果。
// GET /api/java?server=&refresh=1
func (s *Server) handleJava(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	mcVersion := ""
	if server := strings.TrimSpace(r.URL.Query().Get("server")); server != "" {
		row, err := s.hub.Find(server)
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "读取注册表失败: " + err.Error()})
			return
		}
		if row == nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": fmt.Sprintf("找不到实例「%s」", server)})
			return
		}
		mcVersion = registry.GetStr(row, "McVersion")
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	st := s.hub.JavaStatus(r.Context(), mcVersion, refresh)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":            "true",
		"installs":      st.Installs,
		"required":      st.Required,
		"requiredLabel": st.RequiredLabel,
		"selected":      st.Selected,
		"root":          st.Root,
		"downloadBusy":  st.DownloadBusy,
		"downloadText":  st.DownloadText,
	})
}

// handleJavaInstall 下载并安装指定主版本的 Adoptium Temurin JRE（异步，进度见 /api/java 与日志流）。
// POST /api/java/install {"major": 21}
func (s *Server) handleJavaInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Major int `json:"major"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	if body.Major < 8 || body.Major > 30 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "major 必须在 8 到 30 之间"})
		return
	}
	if err := s.hub.InstallJava(body.Major); err != nil {
		s.writeJSON(w, http.StatusConflict, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]string{"ok": "true"})
}

// instanceDir 实例目录（空配置时用当前目录）。
func instanceDir(mgr *daemon.Manager) string {
	dir := mgr.Config().ServerDir
	if dir == "" {
		dir = "."
	}
	return dir
}

// handleShutdown 优雅停止所有运行中的实例并退出守护进程（客户端「退出」时调用）。
// 响应先返回，随后在后台执行 StopAll（每个实例最多等 20 秒保存退出），完成后进程退出。
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	go func() {
		time.Sleep(100 * time.Millisecond) // 让响应先发出去
		s.hub.StopAll()
		os.Exit(0)
	}()
}
