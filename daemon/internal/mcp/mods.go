package mcp

import (
	"context"
	"fmt"
	"strings"

	"pcldaemon/internal/daemon"
)

// ModManager 用注册表行构造一个临时的 daemon.Manager，复用守护进程的模组 / 插件管理逻辑
// （目录选择、版本过滤、来源索引、旧版本替换、路径校验都在 daemon 包里）。
func ModManager(row map[string]any) *daemon.Manager {
	return daemon.NewManager(daemon.Config{
		Name:      GetStr(row, "Name"),
		Type:      GetStr(row, "Type"),
		McVersion: GetStr(row, "McVersion"),
		ServerDir: GetStr(row, "Directory"),
		MaxRamMB:  GetInt(row, "MaxMemory", 2048),
		MinRamMB:  GetInt(row, "MinMemory", 512),
	})
}

// SearchMods 在 Modrinth 上搜索模组（daemon.KindMod）或插件（daemon.KindPlugin）。
func SearchMods(ctx context.Context, query, mc, projectType string, limit int) ([]daemon.ModProject, int, error) {
	return daemon.SearchMods(ctx, query, mc, projectType, "downloads", limit, 0)
}

// ModVersionsFor 返回对给定实例（服务端类型 + MC 版本）可用的模组 / 插件版本。
func ModVersionsFor(ctx context.Context, projectID, serverType, mcVersion string) ([]daemon.ModVersion, error) {
	_, loaders, ok := daemon.KindForType(serverType)
	if !ok {
		return nil, fmt.Errorf("实例类型 %s 不支持模组 / 插件管理", serverType)
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("projectId 为空")
	}
	versions, err := daemon.ProjectVersions(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return daemon.FilterVersionsFor(versions, mcVersion, loaders), nil
}
