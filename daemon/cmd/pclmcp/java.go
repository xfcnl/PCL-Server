package main

import (
	"context"
	"fmt"

	"pcldaemon/internal/javaenv"
)

// installJava 下载并安装指定主版本的 Adoptium Temurin JRE 到托管目录（同步执行，供 MCP 调用）。
func (s *server) installJava(ctx context.Context, major int) (string, bool) {
	if major < 8 || major > 30 {
		return "major 必须在 8–30 之间（例如 8 / 17 / 21）。", true
	}
	inst, err := javaenv.Install(ctx, major, nil)
	if err != nil {
		return "安装 Java 失败：" + err.Error(), true
	}
	return fmt.Sprintf("已安装 %s %s\n路径: %s", inst.Vendor, inst.Version, inst.Path), false
}
