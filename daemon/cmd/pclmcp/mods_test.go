package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pcldaemon/internal/mcp"
)

// newModsTestServer 构造一个带临时注册表的 MCP server：
// paper1（Paper 1.21.4，带一个插件与一个 mods/ 文件）与 vanilla1（Vanilla 1.21.4）。
func newModsTestServer(t *testing.T) (srv *server, paperDir string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("PCL_DESKTOP_DATA", root) // NewStore 读取该环境变量
	store := mcp.NewStore()

	paperDir = filepath.Join(root, "servers", "paper1")
	for _, d := range []string{filepath.Join(paperDir, "plugins"), filepath.Join(paperDir, "mods")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(paperDir, "plugins", "EssentialsX.jar"), []byte("plugin"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paperDir, "mods", "Sodium.jar"), []byte("mod"), 0o644); err != nil {
		t.Fatal(err)
	}

	row := map[string]any{}
	mcp.SetStr(row, "Id", "PAPER1")
	mcp.SetStr(row, "Name", "paper1")
	mcp.SetStr(row, "Type", "Paper")
	mcp.SetStr(row, "McVersion", "1.21.4")
	mcp.SetStr(row, "Directory", paperDir)

	vanilla := map[string]any{}
	mcp.SetStr(vanilla, "Id", "VANILLA1")
	mcp.SetStr(vanilla, "Name", "vanilla1")
	mcp.SetStr(vanilla, "Type", "Vanilla")
	mcp.SetStr(vanilla, "McVersion", "1.21.4")
	mcp.SetStr(vanilla, "Directory", filepath.Join(root, "servers", "vanilla1"))

	if err := store.Save([]map[string]any{row, vanilla}); err != nil {
		t.Fatal(err)
	}
	return &server{store: store, rt: mcp.NewRuntime()}, paperDir
}

func TestMCPListMods(t *testing.T) {
	s, _ := newModsTestServer(t)

	text, isErr := s.route(context.Background(), "list_mods", map[string]any{"server": "paper1"})
	if isErr {
		t.Fatalf("list_mods 不应报错: %s", text)
	}
	if !strings.Contains(text, "EssentialsX.jar") || !strings.Contains(text, "插件") {
		t.Errorf("应列出 plugins/ 下的插件: %s", text)
	}
	if strings.Contains(text, "Sodium.jar") {
		t.Errorf("Paper 实例不应列出 mods/ 下的文件: %s", text)
	}

	// Vanilla 实例不支持
	text, isErr = s.route(context.Background(), "list_mods", map[string]any{"server": "vanilla1"})
	if !isErr || !strings.Contains(text, "不支持") {
		t.Errorf("Vanilla 实例应报不支持: isErr=%v %s", isErr, text)
	}

	// 缺少 server
	text, isErr = s.route(context.Background(), "list_mods", map[string]any{})
	if !isErr {
		t.Errorf("缺少 server 应报错: %s", text)
	}
}

func TestMCPToggleAndRemoveMod(t *testing.T) {
	s, paperDir := newModsTestServer(t)

	// 禁用 → 文件移到 plugins_disabled/
	text, isErr := s.route(context.Background(), "toggle_mod", map[string]any{"server": "paper1", "file": "EssentialsX.jar"})
	if isErr || !strings.Contains(text, "已禁用") {
		t.Fatalf("toggle_mod 禁用应成功: isErr=%v %s", isErr, text)
	}
	if _, err := os.Stat(filepath.Join(paperDir, "plugins_disabled", "EssentialsX.jar")); err != nil {
		t.Fatalf("禁用后文件应在 plugins_disabled/: %v", err)
	}
	// 再启用
	text, isErr = s.route(context.Background(), "toggle_mod", map[string]any{"server": "paper1", "file": "EssentialsX.jar"})
	if isErr || !strings.Contains(text, "已启用") {
		t.Fatalf("toggle_mod 启用应成功: isErr=%v %s", isErr, text)
	}

	// 缺 file
	text, isErr = s.route(context.Background(), "toggle_mod", map[string]any{"server": "paper1"})
	if !isErr || !strings.Contains(text, "file") {
		t.Errorf("缺少 file 应报错: isErr=%v %s", isErr, text)
	}

	// 删除：未传 confirm=true 应被拒绝，文件仍在
	text, isErr = s.route(context.Background(), "remove_mod", map[string]any{"server": "paper1", "file": "EssentialsX.jar"})
	if !isErr || !strings.Contains(text, "confirm=true") {
		t.Errorf("未确认的删除应报错: isErr=%v %s", isErr, text)
	}
	if _, err := os.Stat(filepath.Join(paperDir, "plugins", "EssentialsX.jar")); err != nil {
		t.Fatalf("未确认时不应删除文件: %v", err)
	}

	// 带 confirm=true 才真正删除
	text, isErr = s.route(context.Background(), "remove_mod", map[string]any{"server": "paper1", "file": "EssentialsX.jar", "confirm": true})
	if isErr || !strings.Contains(text, "已删除") {
		t.Fatalf("确认后删除应成功: isErr=%v %s", isErr, text)
	}
	if _, err := os.Stat(filepath.Join(paperDir, "plugins", "EssentialsX.jar")); err == nil {
		t.Fatal("确认删除后文件应不存在")
	}
	// 不应波及 mods/ 下的文件
	if _, err := os.Stat(filepath.Join(paperDir, "mods", "Sodium.jar")); err != nil {
		t.Fatalf("mods/Sodium.jar 不应被删除: %v", err)
	}
}

func TestMCPModToolValidation(t *testing.T) {
	s, _ := newModsTestServer(t)
	ctx := context.Background()

	// search_mods 缺 query：本地校验报错，不发网络请求
	if text, isErr := s.route(ctx, "search_mods", map[string]any{}); !isErr || !strings.Contains(text, "query") {
		t.Errorf("search_mods 缺 query 应报错: isErr=%v %s", isErr, text)
	}
	// search_mods 指向 Vanilla 实例：本地校验报不支持
	if text, isErr := s.route(ctx, "search_mods", map[string]any{"query": "x", "server": "vanilla1"}); !isErr || !strings.Contains(text, "不支持") {
		t.Errorf("Vanilla 实例 search_mods 应报不支持: isErr=%v %s", isErr, text)
	}
	// list_mod_versions 缺 projectId
	if text, isErr := s.route(ctx, "list_mod_versions", map[string]any{"server": "paper1"}); !isErr || !strings.Contains(text, "projectId") {
		t.Errorf("缺 projectId 应报错: isErr=%v %s", isErr, text)
	}
	// install_mod 缺参数
	if text, isErr := s.route(ctx, "install_mod", map[string]any{"server": "paper1", "projectId": "p"}); !isErr || !strings.Contains(text, "versionId") {
		t.Errorf("缺 versionId 应报错: isErr=%v %s", isErr, text)
	}
}

func TestMCPToolSpecsIncludeMods(t *testing.T) {
	want := map[string]bool{
		"list_mods": false, "search_mods": false, "list_mod_versions": false,
		"install_mod": false, "toggle_mod": false, "remove_mod": false,
	}
	for _, spec := range toolSpecs() {
		if _, ok := want[spec.Name]; ok {
			want[spec.Name] = true
		}
		if spec.Description == "" || spec.InputSchema == nil {
			t.Errorf("工具 %s 缺少描述或 schema", spec.Name)
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("工具列表缺少 %s", name)
		}
	}
}
