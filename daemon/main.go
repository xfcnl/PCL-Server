// PCL 服务器面板 —— 守护进程入口
// 用法:  ./pcldaemon 或  go run .
// 默认监听 http://127.0.0.1:8787 （可用 -addr 覆盖）
//
// 安全：所有接口需要 Token。首次启动自动生成并写入 daemon.token（0600），
// 同时在日志打印带 token 的完整访问地址。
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
	"syscall"

	"pcldaemon/internal/api"
	"pcldaemon/internal/daemon"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "监听地址，如 127.0.0.1:8787")
	cfgPath := flag.String("config", "config.json", "配置文件路径")
	tokenFlag := flag.String("token", "", "访问令牌；留空则自动生成（写入 daemon.token）")
	flag.Parse()

	mgr, err := daemon.New(*cfgPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	token := *tokenFlag
	if token == "" {
		token, err = loadOrCreateToken("daemon.token")
		if err != nil {
			log.Fatalf("生成访问令牌失败: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := api.New(mgr, *addr, token)
	go func() {
		<-ctx.Done()
		log.Println("收到退出信号，停止服务器实例…")
		_ = mgr.Stop()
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
		if t := trimToken(string(b)); t != "" {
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

func trimToken(s string) string {
	// 去掉空白与换行，校验为合法 hex 长度
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\n' || s[start] == '\r' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\n' || s[end-1] == '\r' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}
