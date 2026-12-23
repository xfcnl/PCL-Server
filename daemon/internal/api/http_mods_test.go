package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pcldaemon/internal/daemon"
	"pcldaemon/internal/registry"
)

const testToken = "test-token"

// newModsTestServer 起一个带临时注册表的完整 HTTP 处理器：
// paper1（Paper 1.21.4）、fabric1（Fabric 1.21.4）、vanilla1（Vanilla 1.21.4）。
func newModsTestServer(t *testing.T) (root string, h http.Handler) {
	t.Helper()
	root = t.TempDir()
	reg := registry.NewStoreAt(filepath.Join(root, "desktop-servers.json"))
	hub := daemon.NewHub(reg)

	paperDir := filepath.Join(root, "paper")
	fabricDir := filepath.Join(root, "fabric")
	for _, d := range []string{filepath.Join(paperDir, "plugins"), filepath.Join(paperDir, "mods"), fabricDir} {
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

	for _, c := range []struct{ name, typ, mc, dir string }{
		{"paper1", "Paper", "1.21.4", paperDir},
		{"fabric1", "Fabric", "1.21.4", fabricDir},
		{"vanilla1", "Vanilla", "1.21.4", filepath.Join(root, "vanilla")},
	} {
		if err := hub.CreateInstance(c.name, c.typ, c.mc, c.dir); err != nil {
			t.Fatalf("CreateInstance(%s): %v", c.name, err)
		}
	}
	s := New(hub, "", testToken)
	return root, buildMux(s)
}

func doReq(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("X-PCL-Token", testToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestModsListByInstanceType(t *testing.T) {
	_, h := newModsTestServer(t)

	// Paper 实例：只列出 plugins/ 下的插件，不混入 mods/
	rec := doReq(t, h, "GET", "/api/mods/list?server=paper1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("paper1 列表应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	var d struct {
		OK   string           `json:"ok"`
		Mods []daemon.ModFile `json:"mods"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Mods) != 1 || d.Mods[0].File != "EssentialsX.jar" || d.Mods[0].Kind != daemon.KindPlugin || !d.Mods[0].Enabled {
		t.Fatalf("Paper 实例应只列出 plugins/ 下的插件，实际 %+v", d.Mods)
	}

	// Fabric 实例：目录为空，返回空数组而不是 null
	rec = doReq(t, h, "GET", "/api/mods/list?server=fabric1", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mods":[]`) {
		t.Fatalf("fabric1 列表应为空数组，实际 %d: %s", rec.Code, rec.Body.String())
	}

	// Vanilla 实例：不支持
	rec = doReq(t, h, "GET", "/api/mods/list?server=vanilla1", nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "不支持") {
		t.Fatalf("Vanilla 实例应 400 并提示不支持，实际 %d: %s", rec.Code, rec.Body.String())
	}

	// 缺少 server 参数
	rec = doReq(t, h, "GET", "/api/mods/list", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺少 server 应 400，实际 %d", rec.Code)
	}
}

func TestModsToggleAndRemove(t *testing.T) {
	root, h := newModsTestServer(t)
	paperDir := filepath.Join(root, "paper")

	// 禁用插件 → 200 且 enabled=false
	rec := doReq(t, h, "POST", "/api/mods/toggle", map[string]any{"server": "paper1", "file": "EssentialsX.jar"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("禁用应成功，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(paperDir, "plugins_disabled", "EssentialsX.jar")); err != nil {
		t.Fatalf("禁用后文件应在 plugins_disabled/: %v", err)
	}

	// 列表里应显示为禁用状态
	rec = doReq(t, h, "GET", "/api/mods/list?server=paper1", nil)
	if !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("列表应显示禁用状态: %s", rec.Body.String())
	}

	// 路径穿越文件名 → 400
	rec = doReq(t, h, "POST", "/api/mods/toggle", map[string]any{"server": "paper1", "file": "../mods/Sodium.jar"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("路径穿越应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}

	// 删除插件 → 200，plugins_disabled/ 与 plugins/ 都没有了
	rec = doReq(t, h, "POST", "/api/mods/remove", map[string]any{"server": "paper1", "file": "EssentialsX.jar"})
	if rec.Code != http.StatusOK {
		t.Fatalf("删除应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	for _, d := range []string{"plugins", "plugins_disabled"} {
		if _, err := os.Stat(filepath.Join(paperDir, d, "EssentialsX.jar")); err == nil {
			t.Fatalf("%s/ 下不应再存在 EssentialsX.jar", d)
		}
	}
	// Paper 实例的删除操作不应波及 mods/ 下的文件
	if _, err := os.Stat(filepath.Join(paperDir, "mods", "Sodium.jar")); err != nil {
		t.Fatalf("mods/Sodium.jar 不应被删除: %v", err)
	}

	// 删除不存在的文件 → 400
	rec = doReq(t, h, "POST", "/api/mods/remove", map[string]any{"server": "paper1", "file": "Nope.jar"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("删除不存在的插件应 400，实际 %d", rec.Code)
	}

	// GET 方法不允许
	rec = doReq(t, h, "GET", "/api/mods/toggle?server=paper1", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET toggle 应 405，实际 %d", rec.Code)
	}
}

func TestModsVersionsFilteredByServer(t *testing.T) {
	_, h := newModsTestServer(t)

	fixture := []daemon.ModVersion{
		{ID: "fabric-1214", VersionNumber: "1.0.0", GameVersions: []string{"1.21.4"}, Loaders: []string{"fabric"}, ServerSide: "required"},
		{ID: "forge-1214", VersionNumber: "2.0.0", GameVersions: []string{"1.21.4"}, Loaders: []string{"forge"}, ServerSide: "required"},
		{ID: "paper-1214", VersionNumber: "3.0.0", GameVersions: []string{"1.21.4"}, Loaders: []string{"paper", "spigot"}, ServerSide: "required"},
		{ID: "paper-1201", VersionNumber: "0.9.0", GameVersions: []string{"1.20.1"}, Loaders: []string{"paper"}, ServerSide: "required"},
		{ID: "fabric-1201", VersionNumber: "0.8.0", GameVersions: []string{"1.20.1"}, Loaders: []string{"fabric"}, ServerSide: "required"},
	}
	oldPV := modProjectVersions
	modProjectVersions = func(ctx context.Context, projectID string) ([]daemon.ModVersion, error) {
		return fixture, nil
	}
	defer func() { modProjectVersions = oldPV }()

	idsOf := func(t *testing.T, path string) []string {
		t.Helper()
		rec := doReq(t, h, "GET", path, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 应 200，实际 %d: %s", path, rec.Code, rec.Body.String())
		}
		var d struct {
			Versions []daemon.ModVersion `json:"versions"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(d.Versions))
		for _, v := range d.Versions {
			ids = append(ids, v.ID)
		}
		return ids
	}

	// Paper 1.21.4：只保留 paper 加载器 + 1.21.4
	if got := idsOf(t, "/api/mods/versions?project_id=p1&server=paper1"); len(got) != 1 || got[0] != "paper-1214" {
		t.Errorf("paper1 过滤结果 = %v，期望 [paper-1214]", got)
	}
	// Fabric 1.21.4：只保留 fabric 加载器 + 1.21.4
	if got := idsOf(t, "/api/mods/versions?project_id=p1&server=fabric1"); len(got) != 1 || got[0] != "fabric-1214" {
		t.Errorf("fabric1 过滤结果 = %v，期望 [fabric-1214]", got)
	}
	// 不带 server：保持旧行为，返回全部
	if got := idsOf(t, "/api/mods/versions?project_id=p1"); len(got) != len(fixture) {
		t.Errorf("不带 server 应返回全部 %d 个，实际 %v", len(fixture), got)
	}

	// Vanilla 实例：不支持（本地校验，不应触发在线查询）
	rec := doReq(t, h, "GET", "/api/mods/versions?project_id=p1&server=vanilla1", nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "不支持") {
		t.Errorf("Vanilla 实例应 400 并提示不支持，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 不存在的实例
	rec = doReq(t, h, "GET", "/api/mods/versions?project_id=p1&server=nope", nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "找不到实例") {
		t.Errorf("不存在的实例应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 缺 project_id
	rec = doReq(t, h, "GET", "/api/mods/versions?server=paper1", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("缺 project_id 应 400，实际 %d", rec.Code)
	}
}

func TestModsSearchUsesInstance(t *testing.T) {
	_, h := newModsTestServer(t)

	type call struct{ query, mc, projectType string }
	var calls []call
	oldSearch := modSearch
	modSearch = func(ctx context.Context, query, mc, projectType, index string, limit, offset int) ([]daemon.ModProject, int, error) {
		calls = append(calls, call{query, mc, projectType})
		return []daemon.ModProject{{ID: "AANobbMI", Title: "Sodium", Description: "blazing fast"}}, 1, nil
	}
	defer func() { modSearch = oldSearch }()

	// Fabric 实例：自动搜模组，并默认用实例的 MC 版本
	rec := doReq(t, h, "GET", "/api/mods/search?q=sodium&server=fabric1", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "AANobbMI") || !strings.Contains(rec.Body.String(), `"type":"mod"`) {
		t.Fatalf("fabric1 搜索应成功并返回模组结果，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// Paper 实例：自动搜插件
	rec = doReq(t, h, "GET", "/api/mods/search?q=essentials&server=paper1", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"type":"plugin"`) {
		t.Fatalf("paper1 搜索应成功并返回插件结果，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 显式 mc 覆盖实例版本
	rec = doReq(t, h, "GET", "/api/mods/search?q=sodium&server=fabric1&mc=1.20.1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("显式 mc 搜索应成功，实际 %d", rec.Code)
	}
	// 不带 server：type 参数生效，默认 mod
	rec = doReq(t, h, "GET", "/api/mods/search?q=sodium", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("无 server 搜索应成功，实际 %d", rec.Code)
	}
	rec = doReq(t, h, "GET", "/api/mods/search?q=essentials&type=plugin", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("type=plugin 搜索应成功，实际 %d", rec.Code)
	}

	want := []call{
		{"sodium", "1.21.4", "mod"},
		{"essentials", "1.21.4", "plugin"},
		{"sodium", "1.20.1", "mod"},
		{"sodium", "", "mod"},
		{"essentials", "", "plugin"},
	}
	if len(calls) != len(want) {
		t.Fatalf("搜索调用次数 = %d，期望 %d：%+v", len(calls), len(want), calls)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("第 %d 次搜索参数 = %+v，期望 %+v", i+1, calls[i], want[i])
		}
	}

	// 校验类错误（不应触发在线搜索）
	n := len(calls)
	rec = doReq(t, h, "GET", "/api/mods/search?server=fabric1", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("缺 q 应 400，实际 %d", rec.Code)
	}
	rec = doReq(t, h, "GET", "/api/mods/search?q=x&server=vanilla1", nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "不支持") {
		t.Errorf("Vanilla 实例搜索应 400 并提示不支持，实际 %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, h, "GET", "/api/mods/search?q=x&server=nope", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("不存在的实例应 400，实际 %d", rec.Code)
	}
	if len(calls) != n {
		t.Errorf("校验失败的请求不应触发在线搜索，多调用了 %d 次", len(calls)-n)
	}
}
