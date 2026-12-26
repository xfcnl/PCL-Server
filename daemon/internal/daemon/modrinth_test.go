package daemon

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestKindForType(t *testing.T) {
	cases := []struct {
		in      string
		kind    string
		loaders []string
		ok      bool
	}{
		{"Fabric", KindMod, []string{"fabric"}, true},
		{"forge", KindMod, []string{"forge"}, true},
		{"NeoForge", KindMod, []string{"neoforge"}, true},
		{"Paper", KindPlugin, []string{"paper", "spigot", "bukkit"}, true},
		{"Purpur", KindPlugin, []string{"purpur", "paper", "spigot", "bukkit"}, true},
		{"Folia", KindPlugin, []string{"folia"}, true},
		{"Vanilla", "", nil, false},
		{"", "", nil, false},
	}
	for _, c := range cases {
		kind, loaders, ok := KindForType(c.in)
		if kind != c.kind || ok != c.ok || !reflect.DeepEqual(loaders, c.loaders) {
			t.Errorf("KindForType(%q) = (%q, %v, %v)，期望 (%q, %v, %v)", c.in, kind, loaders, ok, c.kind, c.loaders, c.ok)
		}
	}
}

func TestFilterVersionsFor(t *testing.T) {
	versions := []ModVersion{
		{ID: "fabric-1214", GameVersions: []string{"1.21.4"}, Loaders: []string{"fabric"}},
		{ID: "forge-1214", GameVersions: []string{"1.21.4"}, Loaders: []string{"forge"}},
		{ID: "fabric-1201", GameVersions: []string{"1.20.1"}, Loaders: []string{"fabric"}},
		{ID: "no-loaders", GameVersions: []string{"1.21.4"}},
	}
	ids := func(vs []ModVersion) []string {
		out := make([]string, 0, len(vs))
		for _, v := range vs {
			out = append(out, v.ID)
		}
		return out
	}
	// Fabric 1.21.4：只要 fabric + 1.21.4（没写 loaders 的版本不因加载器被误杀）
	if got, want := ids(FilterVersionsFor(versions, "1.21.4", []string{"fabric"})), []string{"fabric-1214", "no-loaders"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Fabric 过滤结果 = %v，期望 %v", got, want)
	}
	// 实例 MC 版本为空：只按加载器过滤
	if got, want := ids(FilterVersionsFor(versions, "", []string{"forge"})), []string{"forge-1214", "no-loaders"}; !reflect.DeepEqual(got, want) {
		t.Errorf("仅加载器过滤 = %v，期望 %v", got, want)
	}
	// 不传加载器：只按 MC 版本过滤
	if got, want := ids(FilterVersionsFor(versions, "1.20.1", nil)), []string{"fabric-1201"}; !reflect.DeepEqual(got, want) {
		t.Errorf("仅版本过滤 = %v，期望 %v", got, want)
	}
	// 不传任何条件：全部保留
	if got := FilterVersionsFor(versions, "", nil); len(got) != len(versions) {
		t.Errorf("无条件过滤应保留 %d 条，实际 %d", len(versions), len(got))
	}
	// 空输入返回非 nil 空切片（JSON 序列化为 [] 而不是 null）
	if got := FilterVersionsFor(nil, "1.21.4", []string{"fabric"}); got == nil || len(got) != 0 {
		t.Errorf("空输入应返回非 nil 空切片，实际 %#v", got)
	}
}

func TestSearchModsFacets(t *testing.T) {
	var gotFacets, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotFacets = r.URL.Query().Get("facets")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hits":[],"total_hits":0,"offset":0}`))
	}))
	defer srv.Close()
	old := modrinthAPI
	modrinthAPI = srv.URL
	defer func() { modrinthAPI = old }()

	ctx := context.Background()
	if _, _, err := SearchMods(ctx, "sodium", "1.21.4 1.21.3", "", "downloads", 10, 0); err != nil {
		t.Fatalf("搜索失败: %v", err)
	}
	var facets [][]string
	if err := json.Unmarshal([]byte(gotFacets), &facets); err != nil {
		t.Fatalf("facets 不是合法 JSON: %q", gotFacets)
	}
	// 多个 MC 版本必须在同一个内层数组（OR），不能拆成多个 AND 条件
	want := [][]string{{"project_type:mod"}, {"versions:1.21.4", "versions:1.21.3"}}
	if !reflect.DeepEqual(facets, want) {
		t.Errorf("facets = %v，期望 %v", facets, want)
	}
	if gotPath != "/v2/search" {
		t.Errorf("请求路径 = %q，期望 /v2/search", gotPath)
	}

	// 插件搜索：project_type 应为 plugin；不传 mc 时不带 versions 条件
	if _, _, err := SearchMods(ctx, "essentialsx", "", "plugin", "downloads", 10, 0); err != nil {
		t.Fatalf("搜索失败: %v", err)
	}
	wantPlugin := [][]string{{"project_type:plugin"}}
	if err := json.Unmarshal([]byte(gotFacets), &facets); err != nil {
		t.Fatalf("facets 不是合法 JSON: %q", gotFacets)
	}
	if !reflect.DeepEqual(facets, wantPlugin) {
		t.Errorf("插件搜索 facets = %v，期望 %v", facets, wantPlugin)
	}
}

func TestSafeModName(t *testing.T) {
	for in, want := range map[string]string{
		"Sodium.jar":      "Sodium.jar",
		"  JEI.jar ":      "JEI.jar",
		"EssentialsX.jar": "EssentialsX.jar",
	} {
		if got := safeModName(in); got != want {
			t.Errorf("safeModName(%q) = %q，期望 %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "   ", ".", "..", "../evil.jar", `..\evil.jar`, "a/b.jar", `a\b.jar`} {
		if got := safeModName(bad); got != "" {
			t.Errorf("safeModName(%q) 应被拒绝，实际返回 %q", bad, got)
		}
	}
}

func TestModsDirsByInstanceType(t *testing.T) {
	// Paper：插件走 plugins/，不碰 mods/
	dir := t.TempDir()
	m := NewManager(Config{Type: "Paper", McVersion: "1.21.4", ServerDir: dir})
	if err := os.MkdirAll(filepath.Join(dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugins", "EssentialsX.jar"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mods", "Sodium.jar"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	mods, err := m.ListMods()
	if err != nil {
		t.Fatalf("ListMods: %v", err)
	}
	if len(mods) != 1 || mods[0].File != "EssentialsX.jar" || mods[0].Kind != KindPlugin || !mods[0].Enabled {
		t.Fatalf("Paper 实例应只列出 plugins/ 下的插件，实际 %+v", mods)
	}

	// 禁用 → 文件移到 plugins_disabled/
	on, err := m.ToggleMod("EssentialsX.jar")
	if err != nil || on {
		t.Fatalf("禁用失败: on=%v err=%v", on, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins_disabled", "EssentialsX.jar")); err != nil {
		t.Fatalf("禁用后文件应在 plugins_disabled/: %v", err)
	}
	mods, _ = m.ListMods()
	if len(mods) != 1 || mods[0].Enabled {
		t.Fatalf("禁用后列表状态不对: %+v", mods)
	}

	// 重新启用
	on, err = m.ToggleMod("EssentialsX.jar")
	if err != nil || !on {
		t.Fatalf("启用失败: on=%v err=%v", on, err)
	}

	// 删除
	if err := m.RemoveMod("EssentialsX.jar"); err != nil {
		t.Fatalf("RemoveMod: %v", err)
	}
	if mods, _ = m.ListMods(); len(mods) != 0 {
		t.Fatalf("删除后列表应为空: %+v", mods)
	}

	// 路径穿越文件名应被拒绝
	if _, err := m.ToggleMod("../mods/Sodium.jar"); err == nil {
		t.Fatal("路径穿越文件名应被拒绝")
	}
	if err := m.RemoveMod("../mods/Sodium.jar"); err == nil {
		t.Fatal("删除时路径穿越文件名应被拒绝")
	}
	if err := m.RemoveMod("Nope.jar"); err == nil {
		t.Fatal("删除不存在的插件应报错")
	}
	// mods/ 下的文件不应被 Paper 实例的删除操作波及
	if _, err := os.Stat(filepath.Join(dir, "mods", "Sodium.jar")); err != nil {
		t.Fatalf("mods/ 下的文件不应被删除: %v", err)
	}

	// Vanilla 不支持模组 / 插件管理
	v := NewManager(Config{Type: "Vanilla", ServerDir: t.TempDir()})
	if _, err := v.ListMods(); err == nil {
		t.Fatal("Vanilla 实例 ListMods 应报错")
	}
	if _, err := v.ToggleMod("x.jar"); err == nil {
		t.Fatal("Vanilla 实例 ToggleMod 应报错")
	}
	if err := v.RemoveMod("x.jar"); err == nil {
		t.Fatal("Vanilla 实例 RemoveMod 应报错")
	}
}

func TestInstallModByInstanceType(t *testing.T) {
	const (
		projID     = "test-project-install-1"
		fabricBody = "fabric-mod-bytes"
		pluginBody = "paper-plugin-bytes"
	)
	sum := func(s string) string {
		h := sha1.Sum([]byte(s))
		return hex.EncodeToString(h[:])
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/project/" + projID + "/version":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": "v-fabric", "version_number": "1.0.0", "game_versions": []string{"1.21.4"},
					"loaders": []string{"fabric"}, "environment": "server_only",
					"files": []map[string]any{{
						"url": srv.URL + "/fabric.jar", "filename": "FabricMod.jar",
						"hashes": map[string]string{"sha1": sum(fabricBody)},
					}},
				},
				{
					"id": "v-plugin", "version_number": "2.0.0", "game_versions": []string{"1.21.4"},
					"loaders": []string{"paper", "spigot"}, "environment": "server_only",
					"files": []map[string]any{{
						"url": srv.URL + "/plugin.jar", "filename": "EssentialsX.jar",
						"hashes": map[string]string{"sha1": sum(pluginBody)},
					}},
				},
				{
					"id": "v-plugin-old", "version_number": "1.0.0", "game_versions": []string{"1.20.1"},
					"loaders": []string{"paper"}, "environment": "server_only",
					"files": []map[string]any{{
						"url": srv.URL + "/plugin-old.jar", "filename": "Old.jar",
						"hashes": map[string]string{"sha1": sum("old")},
					}},
				},
			})
		case "/fabric.jar":
			_, _ = w.Write([]byte(fabricBody))
		case "/plugin.jar":
			_, _ = w.Write([]byte(pluginBody))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := modrinthAPI
	modrinthAPI = srv.URL
	defer func() { modrinthAPI = old }()

	ctx := context.Background()

	// Paper 实例：插件装进 plugins/；Fabric 模组与 1.20.1 的旧插件都应被拒绝
	paperDir := t.TempDir()
	paper := NewManager(Config{Type: "Paper", McVersion: "1.21.4", ServerDir: paperDir})
	paper.InstallMod(ctx, projID, "v-plugin")
	if _, err := os.Stat(filepath.Join(paperDir, "plugins", "EssentialsX.jar")); err != nil {
		t.Fatalf("插件应安装到 plugins/: %v\n日志: %s", err, paper.Tail())
	}
	paper.InstallMod(ctx, projID, "v-fabric")
	if _, err := os.Stat(filepath.Join(paperDir, "plugins", "FabricMod.jar")); err == nil {
		t.Fatal("Paper 实例不应安装 Fabric 模组")
	}
	if !strings.Contains(paper.Tail(), "不匹配") {
		t.Errorf("日志应提示版本不匹配，实际: %s", paper.Tail())
	}
	paper.InstallMod(ctx, projID, "v-plugin-old")
	if _, err := os.Stat(filepath.Join(paperDir, "plugins", "Old.jar")); err == nil {
		t.Fatal("Paper 1.21.4 实例不应安装 1.20.1 的插件")
	}

	// Fabric 实例：模组装进 mods/；Paper 插件应被拒绝
	fabricDir := t.TempDir()
	fabric := NewManager(Config{Type: "Fabric", McVersion: "1.21.4", ServerDir: fabricDir})
	fabric.InstallMod(ctx, projID, "v-fabric")
	if _, err := os.Stat(filepath.Join(fabricDir, "mods", "FabricMod.jar")); err != nil {
		t.Fatalf("模组应安装到 mods/: %v\n日志: %s", err, fabric.Tail())
	}
	fabric.InstallMod(ctx, projID, "v-plugin")
	if _, err := os.Stat(filepath.Join(fabricDir, "mods", "EssentialsX.jar")); err == nil {
		t.Fatal("Fabric 实例不应安装 Paper 插件")
	}
}

func TestInstallModReplacesOldVersion(t *testing.T) {
	const projID = "test-project-upgrade-1"
	sum := func(s string) string {
		h := sha1.Sum([]byte(s))
		return hex.EncodeToString(h[:])
	}
	mkVer := func(id, ver, file string) map[string]any {
		return map[string]any{
			"id": id, "version_number": ver, "game_versions": []string{"1.21.4"},
			"loaders": []string{"fabric"}, "environment": "server_only",
			"files": []map[string]any{{
				"url": "", "filename": file, "hashes": map[string]string{"sha1": sum(file)},
			}},
		}
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/project/"+projID+"/version" {
			vers := []map[string]any{
				mkVer("v1", "1.0.0", "upgrade-mod-1.0.jar"),
				mkVer("v2", "2.0.0", "upgrade-mod-2.0.jar"),
				mkVer("v3", "3.0.0", "upgrade-mod-3.0.jar"),
			}
			for _, v := range vers {
				f := v["files"].([]map[string]any)[0]
				f["url"] = srv.URL + "/" + f["filename"].(string)
			}
			_ = json.NewEncoder(w).Encode(vers)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		switch name {
		case "upgrade-mod-1.0.jar", "upgrade-mod-2.0.jar", "upgrade-mod-3.0.jar":
			_, _ = w.Write([]byte(name)) // 文件内容 = 文件名，sha1 与 mkVer 中一致
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := modrinthAPI
	modrinthAPI = srv.URL
	defer func() { modrinthAPI = old }()

	ctx := context.Background()
	dir := t.TempDir()
	m := NewManager(Config{Type: "Fabric", McVersion: "1.21.4", ServerDir: dir})
	modsDir := filepath.Join(dir, "mods")
	exists := func(p string) bool {
		_, err := os.Stat(p)
		return err == nil
	}

	// 1) 装 1.0 → mods/upgrade-mod-1.0.jar，索引记录来源
	if err := m.InstallMod(ctx, projID, "v1"); err != nil {
		t.Fatalf("安装 v1 失败: %v\n%s", err, m.Tail())
	}
	if !exists(filepath.Join(modsDir, "upgrade-mod-1.0.jar")) {
		t.Fatal("v1 文件未落盘")
	}
	idx := m.loadModIndex()
	if e := idx[KindMod]["upgrade-mod-1.0.jar"]; e.ProjectID != projID || e.VersionID != "v1" {
		t.Fatalf("索引未记录 v1 来源: %+v", idx)
	}

	// 2) 升级到 2.0 → 旧文件被移除，索引只留新版本
	if err := m.InstallMod(ctx, projID, "v2"); err != nil {
		t.Fatalf("安装 v2 失败: %v\n%s", err, m.Tail())
	}
	if exists(filepath.Join(modsDir, "upgrade-mod-1.0.jar")) {
		t.Fatal("升级后旧版本 upgrade-mod-1.0.jar 仍存在")
	}
	if !exists(filepath.Join(modsDir, "upgrade-mod-2.0.jar")) {
		t.Fatal("v2 文件未落盘")
	}
	idx = m.loadModIndex()
	if len(idx[KindMod]) != 1 || idx[KindMod]["upgrade-mod-2.0.jar"].VersionID != "v2" {
		t.Fatalf("升级后索引应只剩 v2: %+v", idx)
	}
	if !strings.Contains(m.Tail(), "已移除旧版本 upgrade-mod-1.0.jar") {
		t.Errorf("日志应记录移除旧版本，实际: %s", m.Tail())
	}

	// 3) 旧版本被禁用（在 mods_disabled/）时升级 → 禁用目录里的旧文件也要清掉
	if on, err := m.ToggleMod("upgrade-mod-2.0.jar"); err != nil || on {
		t.Fatalf("禁用失败: on=%v err=%v", on, err)
	}
	if !exists(filepath.Join(dir, "mods_disabled", "upgrade-mod-2.0.jar")) {
		t.Fatal("禁用后文件应在 mods_disabled/")
	}
	if err := m.InstallMod(ctx, projID, "v3"); err != nil {
		t.Fatalf("安装 v3 失败: %v\n%s", err, m.Tail())
	}
	if exists(filepath.Join(dir, "mods_disabled", "upgrade-mod-2.0.jar")) {
		t.Fatal("升级后禁用目录里的旧版本应被移除")
	}
	mods, err := m.ListMods()
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 || mods[0].File != "upgrade-mod-3.0.jar" || !mods[0].Enabled || mods[0].ProjectID != projID || mods[0].VersionID != "v3" {
		t.Fatalf("升级后列表应只剩 v3 且带来源信息: %+v", mods)
	}

	// 4) 删除后索引条目同步清理
	if err := m.RemoveMod("upgrade-mod-3.0.jar"); err != nil {
		t.Fatalf("RemoveMod: %v", err)
	}
	if idx = m.loadModIndex(); len(idx[KindMod]) != 0 {
		t.Fatalf("删除后索引应为空: %+v", idx)
	}

	// 5) 索引损坏不影响列表与后续安装
	if err := os.WriteFile(filepath.Join(dir, modIndexName), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.InstallMod(ctx, projID, "v1"); err != nil {
		t.Fatalf("索引损坏后安装应仍可成功: %v\n%s", err, m.Tail())
	}
	if mods, err = m.ListMods(); err != nil || len(mods) != 1 || mods[0].ProjectID != projID {
		t.Fatalf("索引损坏后列表应正常工作: mods=%+v err=%v", mods, err)
	}
	if idx = m.loadModIndex(); idx[KindMod]["upgrade-mod-1.0.jar"].VersionID != "v1" {
		t.Fatalf("索引应被重建: %+v", idx)
	}
}
