// Package app 提供守护进程入口，供根 main.go 与单文件客户端（-daemon 模式）共用。
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"pcldaemon/internal/api"
	"pcldaemon/internal/daemon"
	"pcldaemon/internal/registry"
)

// RunDaemon 启动实例注册表/Hub 与 HTTP 服务，阻塞直到 ctx 取消、收到退出信号或服务退出。
// addr 为空默认 127.0.0.1:8787；cfgPath 为旧版单实例 config.json（仅用于迁移导入）；
// token 为空时自动生成并写入 daemon.token。
func RunDaemon(ctx context.Context, addr, cfgPath, token string) error {
	if addr == "" {
		addr = "127.0.0.1:8787"
	}

	reg := registry.NewStore()
	hub := daemon.NewHub(reg)
	if imported, err := hub.ImportConfigJSON(cfgPath); err != nil {
		log.Printf("警告: 旧配置导入失败: %v", err)
	} else if imported {
		log.Println("已从旧版 config.json 导入实例到注册表")
	}

	if token == "" {
		var err error
		token, err = LoadOrCreateToken("daemon.token")
		if err != nil {
			return fmt.Errorf("生成访问令牌失败: %w", err)
		}
	}

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := api.New(hub, addr, token)
	go func() {
		<-sigCtx.Done()
		log.Println("收到退出信号，正在停止运行中的实例…")
		hub.StopAll()
	}()

	log.Printf("PCL 守护进程启动: http://%s", addr)
	log.Printf("访问地址（含令牌，勿外泄）: http://%s/?token=%s", addr, token)
	return srv.Listen(sigCtx)
}

// LoadOrCreateToken 读取或生成访问令牌文件（0600，仅本机用户可读）。
func LoadOrCreateToken(path string) (string, error) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if b, err := os.ReadFile(path); err == nil {
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, nil
		}
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	return token, nil
}
