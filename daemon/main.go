// PCL 服务器面板 —— 守护进程入口（多实例）
// 用法:  ./pcldaemon 或  go run .
// 默认监听 http://127.0.0.1:8787 （可用 -addr 覆盖）
//
// 实例注册表：与 .NET 版共用的 %LOCALAPPDATA%\PCL.Server\desktop-servers.json；
// 若注册表为空且存在旧版 config.json，会自动导入为首个实例。
//
// 安全：所有接口需要 Token。首次启动自动生成并写入 daemon.token（0600）。
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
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

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "监听地址，如 127.0.0.1:8787")
	cfgPath := flag.String("config", "config.json", "旧版单实例配置（仅用于迁移导入）")
	tokenFlag := flag.String("token", "", "访问令牌；留空则自动生成（写入 daemon.token）")
	flag.Parse()

	reg := registry.NewStore()
	hub := daemon.NewHub(reg)
	if imported, err := hub.ImportConfigJSON(*cfgPath); err != nil {
		log.Printf("警告: 旧配置导入失败: %v", err)
	} else if imported {
		log.Println("已从旧版 config.json 导入实例到注册表")
	}

	token := *tokenFlag
	if token == "" {
		var err error
		token, err = loadOrCreateToken("daemon.token")
		if err != nil {
			log.Fatalf("生成访问令牌失败: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := api.New(hub, *addr, token)
	go func() {
		<-ctx.Done()
		log.Println("收到退出信号，正在停止运行中的实例…")
		hub.StopAll()
	}()

	log.Printf("PCL 守护进程启动: http://%s", *addr)
	log.Printf("访问地址（含令牌，勿外泄）: http://%s/?token=%s", *addr, token)
	if err := srv.Listen(ctx); err != nil {
		log.Fatalf("服务退出: %v", err)
	}
}

// loadOrCreateToken 读取或生成访问令牌文件（0600，仅本机用户可读）。
func loadOrCreateToken(path string) (string, error) {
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
