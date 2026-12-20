// Package api 提供 HTTP 接口与 SSE 日志流，静态资源由 embed 内嵌。
// 所有接口都需要访问令牌（query ?token= 或 X-PCL-Token 头）。
package api

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"

	"pcldaemon/internal/backup"
	"pcldaemon/internal/daemon"
)

//go:embed web
var webFS embed.FS

// Server 组装路由并监听。
type Server struct {
	mgr   *daemon.Manager
	mux   *http.ServeMux
	srv   *http.Server
	addr  string
	token string
}

// New 创建 HTTP 服务。addr 为空默认 127.0.0.1:8787；token 非空时启用鉴权。
func New(mgr *daemon.Manager, addr, token string) *Server {
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	s := &Server{mgr: mgr, addr: addr, token: token, mux: http.NewServeMux()}
	s.mux.HandleFunc("/api/status", s.handleStatus)
	s.mux.HandleFunc("/api/start", s.handleStart)
	s.mux.HandleFunc("/api/stop", s.handleStop)
	s.mux.HandleFunc("/api/logs", s.handleLogs)
	s.mux.HandleFunc("/api/command", s.handleCommand)
	s.mux.HandleFunc("/api/config", s.handleConfig)
	s.mux.HandleFunc("/api/properties", s.handleProperties)
	s.mux.HandleFunc("/api/instances", s.handleInstances)
	s.mux.HandleFunc("/api/versions", s.handleVersions)
	s.mux.HandleFunc("/api/download", s.handleDownload)
	s.mux.HandleFunc("/api/backups", s.handleBackups)
	s.mux.HandleFunc("/api/backup", s.handleBackup)
	s.mux.HandleFunc("/api/restore", s.handleRestore)

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("embed 静态资源失败: %v", err)
	}
	s.mux.Handle("/", http.FileServer(http.FS(sub)))
	return s
}

// Listen 阻塞监听，收到 ctx 取消时优雅关闭。
func (s *Server) Listen(ctx context.Context) error {
	s.srv = &http.Server{Addr: s.addr, Handler: s.auth(s.mux)}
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
	return r.URL.Query().Get("token") == s.token
}

func (s *Server) writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

type statusResp struct {
	Status       string        `json:"status"`
	Pid          int           `json:"pid"`
	Config       daemon.Config `json:"config"`
	DownloadBusy bool          `json:"downloadBusy"`
	DownloadText string        `json:"downloadText,omitempty"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	busy, text := s.mgr.DownloadStatus()
	s.writeJSON(w, http.StatusOK, statusResp{
		Status:       string(s.mgr.Status()),
		Pid:          s.mgr.Pid(),
		Config:       s.mgr.Config(),
		DownloadBusy: busy,
		DownloadText: text,
	})
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	// 注意：传 context.Background() 而非 r.Context()，HTTP 断开不应杀掉服务器进程。
	if err := s.mgr.Start(context.Background()); err != nil {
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
	// 优雅停止可能等待最多约 25 秒，客户端已有状态轮询，不设超时也安全。
	if err := s.mgr.Stop(); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

// handleCommand 接收控制台命令并转发给服务器 stdin。
func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	if err := s.mgr.SendCommand(body.Command); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

// handleConfig：GET 返回当前配置；POST 校验并写回 config.json（仅停止状态）。
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.writeJSON(w, http.StatusOK, s.mgr.Config())
	case http.MethodPost:
		var cfg daemon.Config
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
			return
		}
		if err := s.mgr.SaveConfig(cfg); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	default:
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// handleProperties：GET 读取 server.properties；POST 写回。
func (s *Server) handleProperties(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		props, err := s.mgr.Properties()
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "properties": props})
	case http.MethodPost:
		var body struct {
			Properties []daemon.Prop `json:"properties"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
			return
		}
		if err := s.mgr.SaveProperties(body.Properties); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	default:
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// handleInstances 返回实例列表（当前为单实例，来自 config.json）。
type instanceInfo struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Version string `json:"version"`
	Status  string `json:"status"`
	Jar     string `json:"jar"`
}

func (s *Server) handleInstances(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	cfg := s.mgr.Config()
	name := cfg.Name
	if name == "" {
		name = cfg.Jar
	}
	list := []instanceInfo{{
		Name:   name,
		Status: string(s.mgr.Status()),
		Jar:    cfg.Jar,
	}}
	s.writeJSON(w, http.StatusOK, map[string]any{"instances": list})
}

// handleVersions 返回 Minecraft 版本分组列表（官方源 + 国内镜像回退，10 分钟缓存）。
func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	groups, err := s.mgr.VersionGroups(ctx)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "groups": groups})
}

// handleDownload 启动 Vanilla 服务端下载任务（异步，进度见 /api/status 与日志流）。
// 须显式同意 Minecraft EULA（agreeEula=true），不会代用户签约。
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Version   string `json:"version"`
		Name      string `json:"name"`
		AgreeEula bool   `json:"agreeEula"`
		AutoStart bool   `json:"autoStart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	body.Version = strings.TrimSpace(body.Version)
	if body.Version == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "版本号为空"})
		return
	}
	if !body.AgreeEula {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请先勾选同意 Minecraft EULA"})
		return
	}
	// 原子认领下载任务（防并发重复下载），失败即返回冲突原因。
	if err := s.mgr.BeginDownload(); err != nil {
		s.writeJSON(w, http.StatusConflict, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	go func() {
		defer cancel()
		s.mgr.DownloadVanilla(ctx, body.Version, strings.TrimSpace(body.Name), body.AgreeEula, body.AutoStart)
	}()
	s.writeJSON(w, http.StatusAccepted, map[string]string{"ok": "true"})
}

// handleBackups 列出实例备份（新→旧）。
func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	list, err := backup.List(s.instanceDir())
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
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	running := s.mgr.Status() == daemon.StatusRunning
	if running {
		// 防止备份到写到一半的区域文件（AGENTS.md 坑位表）
		_ = s.mgr.SendCommand("save-off")
		_ = s.mgr.SendCommand("save-all flush")
		time.Sleep(3 * time.Second)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	info, err := backup.Create(ctx, s.instanceDir(), body.Name)
	cancel()
	if running {
		_ = s.mgr.SendCommand("save-on")
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"ok": "false", "error": err.Error()})
		return
	}
	removed, _ := backup.Prune(s.instanceDir(), 10)
	if len(removed) > 0 {
		s.mgr.LogLinef("[备份] 已按保留策略清理 %d 个旧备份", len(removed))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": "true", "backup": info})
}

// handleRestore 从备份还原。要求停止状态；还原前自动做一次保护性备份。
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		File    string `json:"file"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "请求格式错误"})
		return
	}
	if s.mgr.Status() != daemon.StatusStopped {
		s.writeJSON(w, http.StatusConflict, map[string]string{"ok": "false", "error": "服务器运行中，请先停止再还原备份"})
		return
	}
	if !body.Confirm {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"ok": "false", "error": "还原会覆盖当前世界文件，确认请传 confirm=true（会自动先做保护性备份）"})
		return
	}
	dir := s.instanceDir()
	// 保护性备份：还原前的当前状态不直接丢弃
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

// instanceDir 实例目录（空配置时用当前目录）。
func (s *Server) instanceDir() string {
	dir := s.mgr.Config().ServerDir
	if dir == "" {
		dir = "."
	}
	return dir
}

// handleLogs 以 SSE 推送实时日志。先发 history 事件（最近日志），再逐行推送。
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	fmt.Fprintf(w, "event: history\ndata: %q\n\n", s.mgr.Tail())
	fl.Flush()

	ch, cancel := s.mgr.Subscribe()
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
