package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pcldaemon/internal/registry"
)

// .NET 版注册表样例：PascalCase + 未知字段 + 缺 Id（旧桌面端格式）
const sampleRegistry = `[
  {
    "Name": "betetest",
    "Type": "Vanilla",
    "McVersion": "1.21.1",
    "Build": "latest",
    "MaxMemory": 2048,
    "MinMemory": 512,
    "JvmArgs": "-XX:+UseG1GC",
    "JavaPath": "java",
    "Directory": "C:\\servers\\betetest",
    "Properties": { "ServerPort": 25565, "Motd": "A Minecraft Server" },
    "CustomFutureField": {"keep": true}
  }
]`

func newTestStore(t *testing.T, content string) *Store {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "desktop-servers.json")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return registry.NewStoreAt(path)
}

func TestStoreListAndFind(t *testing.T) {
	s := newTestStore(t, sampleRegistry)
	rows, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("应读到 1 个实例，实际 %d", len(rows))
	}
	// 缺 Id 应按目录生成稳定 ID
	row, err := s.Find("betetest")
	if err != nil || row == nil {
		t.Fatalf("按名称查找失败: %v", err)
	}
	if len(GetStr(row, "Id")) != 32 {
		t.Fatalf("自动生成的 ID 长度应为 32 hex，实际 %q", GetStr(row, "Id"))
	}
	if GetInt(row, "MaxMemory", 0) != 2048 {
		t.Fatalf("MaxMemory 解析错误: %v", row["MaxMemory"])
	}
	// 按 ID 再查一次
	row2, _ := s.Find(GetStr(row, "Id"))
	if row2 == nil {
		t.Fatal("按 ID 查找失败")
	}
}

func TestStoreSavePreservesUnknownFields(t *testing.T) {
	s := newTestStore(t, sampleRegistry)
	row, _ := s.Find("betetest")
	SetInt(row, "MaxMemory", 4096)

	rows, _ := s.List()
	for i, r := range rows {
		if GetStr(r, "Name") == "betetest" {
			rows[i] = row
		}
	}
	if err := s.Save(rows); err != nil {
		t.Fatal(err)
	}

	// 重新从磁盘读：未识别字段必须还在
	b, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "CustomFutureField") {
		t.Fatal("保存后丢失了未识别字段")
	}
	var rows2 []map[string]any
	if err := json.Unmarshal(b, &rows2); err != nil {
		t.Fatal(err)
	}
	if GetInt(rows2[0], "MaxMemory", 0) != 4096 {
		t.Fatalf("更新未生效: %v", rows2[0]["MaxMemory"])
	}
}

func TestStoreMissingFile(t *testing.T) {
	s := newTestStore(t, "")
	rows, err := s.List()
	if err != nil || rows != nil {
		t.Fatalf("不存在的注册表应返回空，实际 %v, %v", rows, err)
	}
	if row, _ := s.Find("x"); row != nil {
		t.Fatal("空注册表不应找到实例")
	}
}

func TestStoreRemove(t *testing.T) {
	s := newTestStore(t, sampleRegistry)
	row, _ := s.Find("betetest")
	if err := s.Remove(GetStr(row, "Id")); err != nil {
		t.Fatal(err)
	}
	if rows, _ := s.List(); len(rows) != 0 {
		t.Fatal("删除后应为空")
	}
	if err := s.Remove("nonexistent"); err == nil {
		t.Fatal("删除不存在的实例应报错")
	}
}

func TestRingBuffer(t *testing.T) {
	r := &Ring{}
	for i := 0; i < maxLogLines+50; i++ {
		r.Add(string(rune('a'+i%26)) + itoa(i))
	}
	got := r.Last(10)
	if lines := countLines(got); lines != 10 {
		t.Fatalf("Last(10) 应返回 10 行，实际 %d", lines)
	}
	// 容量封顶
	all := r.Last(maxLogLines)
	if lines := countLines(all); lines != maxLogLines {
		t.Fatalf("环形缓冲应封顶 %d 行，实际 %d", maxLogLines, countLines(all))
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

func countLines(s string) int {
	n := 0
	for _, part := range splitLines(s) {
		if part != "" {
			n++
		}
	}
	return n
}

func splitLines(s string) []string {
	return strings.Split(s, "\n")
}
