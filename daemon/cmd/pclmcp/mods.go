package main

import (
	"context"
	"fmt"
	"strings"

	"pcldaemon/internal/daemon"
	"pcldaemon/internal/mcp"
)

// ---------- 模组 / 插件管理（Modrinth，复用 daemon 包的目录 / 过滤 / 索引逻辑） ----------

func (s *server) listMods(server string) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	mgr := mcp.ModManager(row)
	mods, err := mgr.ListMods()
	if err != nil {
		return err.Error(), true
	}
	kind, loaders, _ := mgr.Kind()
	label := modLabel(kind)
	inst := fmt.Sprintf("%s %s", mcp.GetStr(row, "Type"), mcp.GetStr(row, "McVersion"))
	if len(mods) == 0 {
		return fmt.Sprintf("「%s」（%s）还没有安装%s。可用 search_mods 搜索、install_mod 安装。", mcp.GetStr(row, "Name"), inst, label), false
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "「%s」（%s，加载器 %s）已装 %d 个%s：\n", mcp.GetStr(row, "Name"), inst, strings.Join(loaders, " / "), len(mods), label)
	for _, m := range mods {
		state := "启用"
		if !m.Enabled {
			state = "禁用"
		}
		src := ""
		if m.ProjectID != "" {
			src = fmt.Sprintf(" | projectId=%s versionId=%s", m.ProjectID, m.VersionID)
		}
		fmt.Fprintf(&sb, "- %s | %s | %s%s\n", m.File, state, humanSize(m.Size), src)
	}
	return sb.String(), false
}

func (s *server) searchMods(ctx context.Context, args map[string]any) (string, bool) {
	query := strings.TrimSpace(argStr(args, "query"))
	if query == "" {
		return "缺少必填参数：query。", true
	}
	limit := argInt(args, "limit", 10)
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	projectType := strings.ToLower(strings.TrimSpace(argStr(args, "type")))
	mc := strings.TrimSpace(argStr(args, "mc"))
	scope := ""
	if server := strings.TrimSpace(argStr(args, "server")); server != "" {
		row, errStr := s.findOrErr(server)
		if errStr != "" {
			return errStr, true
		}
		kind, _, ok := daemon.KindForType(mcp.GetStr(row, "Type"))
		if !ok {
			return fmt.Sprintf("实例类型 %s 不支持模组 / 插件管理。", mcp.GetStr(row, "Type")), true
		}
		projectType = kind
		if mc == "" {
			mc = mcp.GetStr(row, "McVersion")
		}
		scope = fmt.Sprintf("实例「%s」（%s %s）", mcp.GetStr(row, "Name"), mcp.GetStr(row, "Type"), mcp.GetStr(row, "McVersion"))
	}
	hits, total, err := mcp.SearchMods(ctx, query, mc, projectType, limit)
	if err != nil {
		return "搜索失败: " + err.Error(), true
	}
	label := modLabel(projectType)
	mcNote := mc
	if mcNote == "" {
		mcNote = "全部版本"
	}
	if len(hits) == 0 {
		return fmt.Sprintf("没有找到匹配的%s（MC %s）。", label, mcNote), false
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "找到 %d 个%s（显示前 %d 个，MC %s）：\n", total, label, len(hits), mcNote)
	if scope != "" {
		sb.WriteString(scope + "\n")
	}
	for _, h := range hits {
		fmt.Fprintf(&sb, "- %s | projectId=%s | 下载 %d | %s\n", h.Title, h.ID, h.Downloads, clip(oneLine(h.Description), 80))
	}
	sb.WriteString("下一步：用 list_mod_versions 查看适配当前实例的版本，再 install_mod 安装。\n")
	return sb.String(), false
}

func (s *server) listModVersions(ctx context.Context, server, projectID string) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "缺少必填参数：projectId（来自 search_mods 的 projectId）。", true
	}
	typ, mc := mcp.GetStr(row, "Type"), mcp.GetStr(row, "McVersion")
	kind, _, ok := daemon.KindForType(typ)
	if !ok {
		return fmt.Sprintf("实例类型 %s 不支持模组 / 插件管理。", typ), true
	}
	versions, err := mcp.ModVersionsFor(ctx, projectID, typ, mc)
	if err != nil {
		return "获取版本列表失败: " + err.Error(), true
	}
	label := modLabel(kind)
	if len(versions) == 0 {
		return fmt.Sprintf("该%s没有适配 %s %s 的可用版本（服务端不可用的版本会被过滤）。", label, typ, mc), false
	}
	const maxShow = 15
	var sb strings.Builder
	fmt.Fprintf(&sb, "适配 %s %s 的%s版本共 %d 个（新→旧，最多显示 %d 个）：\n", typ, mc, label, len(versions), maxShow)
	for i, v := range versions {
		if i >= maxShow {
			break
		}
		fmt.Fprintf(&sb, "- %s | versionId=%s | 加载器 %s | %s\n", v.VersionNumber, v.ID, strings.Join(v.Loaders, "/"), v.Filename)
	}
	sb.WriteString("用 install_mod（server + projectId + versionId）安装。\n")
	return sb.String(), false
}

func (s *server) installMod(ctx context.Context, args map[string]any) (string, bool) {
	row, errStr := s.findOrErr(argStr(args, "server"))
	if errStr != "" {
		return errStr, true
	}
	projectID := strings.TrimSpace(argStr(args, "projectId"))
	versionID := strings.TrimSpace(argStr(args, "versionId"))
	if projectID == "" || versionID == "" {
		return "缺少必填参数：projectId / versionId。先用 search_mods 和 list_mod_versions 查询。", true
	}
	mgr := mcp.ModManager(row)
	if err := mgr.InstallMod(ctx, projectID, versionID); err != nil {
		return fmt.Sprintf("安装失败：%s\n最近日志：\n%s", err.Error(), lastLines(mgr.Tail(), 8)), true
	}
	kind, _, _ := mgr.Kind()
	return fmt.Sprintf("已安装%s（重启服务器后生效）。\n%s", modLabel(kind), lastLines(mgr.Tail(), 6)), false
}

func (s *server) toggleMod(server, file string) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	file = strings.TrimSpace(file)
	if file == "" {
		return "缺少必填参数：file（来自 list_mods）。", true
	}
	if s.rt.IsRunning(mcp.GetStr(row, "Id")) {
		return "服务器运行中，请先用 stop_server 停止再调整模组 / 插件。", true
	}
	mgr := mcp.ModManager(row)
	on, err := mgr.ToggleMod(file)
	if err != nil {
		return err.Error(), true
	}
	state := "已禁用"
	if on {
		state = "已启用"
	}
	return fmt.Sprintf("%s %s（重启服务器后生效）。", file, state), false
}

func (s *server) removeMod(server, file string, confirm bool) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	file = strings.TrimSpace(file)
	if file == "" {
		return "缺少必填参数：file（来自 list_mods）。", true
	}
	if !confirm {
		return "删除模组 / 插件需要显式传 confirm=true。", true
	}
	if s.rt.IsRunning(mcp.GetStr(row, "Id")) {
		return "服务器运行中，请先用 stop_server 停止再删除。", true
	}
	mgr := mcp.ModManager(row)
	if err := mgr.RemoveMod(file); err != nil {
		return err.Error(), true
	}
	return fmt.Sprintf("已删除 %s。", file), false
}

// ---------- 辅助 ----------

func modLabel(kind string) string {
	if kind == daemon.KindPlugin {
		return "插件"
	}
	return "模组"
}

func humanSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func clip(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

// lastLines 返回文本末尾最多 n 行。
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
