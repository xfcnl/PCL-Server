package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPropertiesRoundtrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	m, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	// 把 serverDir 指到临时目录
	m.cfg.ServerDir = dir

	// 写入带注释、空行、含冒号值的 properties
	src := "#Minecraft server properties\n" +
		"#注释行应被跳过\n" +
		"motd=欢迎:你好\n" +
		"server-port=25565\n" +
		"\n" +
		"online-mode=true\n"
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	props, err := m.Properties()
	if err != nil {
		t.Fatal(err)
	}
	if len(props) != 3 {
		t.Fatalf("应解析出 3 条（注释与空行跳过），实际 %d: %+v", len(props), props)
	}
	// 含冒号的值不能被 ':' 拆坏
	for _, p := range props {
		if p.Key == "motd" && p.Value != "欢迎:你好" {
			t.Fatalf("motd 值被冒号拆坏: %q", p.Value)
		}
	}

	// 修改并写回，再读验证
	for i := range props {
		if props[i].Key == "server-port" {
			props[i].Value = "25566"
		}
	}
	if err := m.SaveProperties(props); err != nil {
		t.Fatal(err)
	}
	props2, err := m.Properties()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range props2 {
		if p.Key == "server-port" && p.Value != "25566" {
			t.Fatalf("写回未生效: %q", p.Value)
		}
	}
}

func TestPropertiesMissingFile(t *testing.T) {
	dir := t.TempDir()
	m, err := New(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m.cfg.ServerDir = dir
	if _, err := m.Properties(); err == nil {
		t.Fatal("不存在的 server.properties 应报错")
	}
}

func TestDoneRegex(t *testing.T) {
	cases := map[string]bool{
		`Done (12.345s)! For help, type "help"`:         true,
		`[12:00:00] [Server thread/INFO]: Done (4.3s)!`: true,
		`Done (0.1s)!`: true,
		`DONE (1s)!`:   false,
		`Starting minecraft server version 1.21.1`: false,
	}
	for line, want := range cases {
		if got := doneRe.MatchString(line); got != want {
			t.Fatalf("doneRe(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestSaveConfigDefaults(t *testing.T) {
	dir := t.TempDir()
	m, err := New(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	// 非法值应被纠正
	cfg := Config{MaxRamMB: -1, MinRamMB: 0, Jar: ""}
	if err := m.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if m.cfg.MaxRamMB != 2048 || m.cfg.MinRamMB != 512 || m.cfg.Jar != "server.jar" {
		t.Fatalf("默认值纠正失败: %+v", m.cfg)
	}
	// 落盘验证
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) == 0 {
		t.Fatal("config.json 未写入")
	}
}
