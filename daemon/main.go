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
	"flag"
	"log"

	"pcldaemon/internal/app"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "监听地址，如 127.0.0.1:8787")
	cfgPath := flag.String("config", "config.json", "旧版单实例配置（仅用于迁移导入）")
	tokenFlag := flag.String("token", "", "访问令牌；留空则自动生成（写入 daemon.token）")
	flag.Parse()

	if err := app.RunDaemon(context.Background(), *addr, *cfgPath, *tokenFlag); err != nil {
		log.Fatalf("服务退出: %v", err)
	}
}
