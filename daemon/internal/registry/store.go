// Package registry 实例注册表：与 .NET 版（桌面端/MCP）共用的 JSON 存储层，
// 路径：%LOCALAPPDATA%\PCL.Server\desktop-servers.json（可用 PCL_DESKTOP_DATA 覆盖）。
package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Store 实例注册表：与 .NET 版共用同一 JSON 文件，字段保留 PascalCase 原样，
// 未识别的字段原样保留，保证与桌面端/Beta 1 数据互通。
type Store struct {
	path string
	mu   sync.Mutex
}

// Path 返回注册表文件路径。
func (s *Store) Path() string { return s.path }

// NewStoreAt 用指定路径创建注册表（测试用）。
func NewStoreAt(path string) *Store { return &Store{path: path} }

// NewStore 解析注册表路径：PCL_DESKTOP_DATA 优先，其次 %LOCALAPPDATA%\PCL.Server。
func NewStore() *Store {
	if dataDir := os.Getenv("PCL_DESKTOP_DATA"); dataDir != "" {
		return &Store{path: filepath.Join(dataDir, "desktop-servers.json")}
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return &Store{path: filepath.Join(local, "PCL.Server", "desktop-servers.json")}
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		return &Store{path: filepath.Join(cfg, "PCL.Server", "desktop-servers.json")}
	}
	return &Store{path: "desktop-servers.json"}
}

// List 返回全部实例（读取时补齐缺失 ID）。
func (s *Store) List() ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.read()
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		ensureID(row)
	}
	return rows, nil
}

// Find 按 ID 或名称（不区分大小写）查找实例。
func (s *Store) Find(idOrName string) (map[string]any, error) {
	rows, err := s.List()
	if err != nil {
		return nil, err
	}
	var byName map[string]any
	for _, row := range rows {
		if strings.EqualFold(GetStr(row, "Id"), idOrName) {
			return row, nil
		}
		if byName == nil && strings.EqualFold(GetStr(row, "Name"), idOrName) {
			byName = row
		}
	}
	if byName != nil {
		return byName, nil
	}
	return nil, nil
}

// Save 把整表写回磁盘（原子替换）。
func (s *Store) Save(rows []map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(rows)
}

// Remove 按 ID 删除注册记录。
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.read()
	if err != nil {
		return err
	}
	out := rows[:0]
	found := false
	for _, row := range rows {
		if strings.EqualFold(GetStr(row, "Id"), id) {
			found = true
			continue
		}
		out = append(out, row)
	}
	if !found {
		return errors.New("实例不存在")
	}
	return s.write(out)
}

func (s *Store) read() ([]map[string]any, error) {
	b, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("实例注册表 %s 解析失败: %w", s.path, err)
	}
	for _, row := range rows {
		ensureID(row)
	}
	return rows, nil
}

func (s *Store) write(rows []map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// ensureID 为缺 ID 的旧条目按目录路径生成稳定 ID（与 .NET 版逻辑一致：SHA256 前 32 hex）。
func ensureID(row map[string]any) {
	if id := GetStr(row, "Id"); id != "" {
		return
	}
	dir := GetStr(row, "Directory")
	if dir == "" {
		return
	}
	key := filepath.Clean(dir)
	if filepath.Separator == '\\' {
		key = strings.ToUpper(key)
	}
	sum := sha256.Sum256([]byte(key))
	row["Id"] = hex.EncodeToString(sum[:])[:32]
}

// ---------- map 取值辅助（JSON 数字一律 float64） ----------

func GetStr(row map[string]any, key string, def ...string) string {
	if v, ok := row[key].(string); ok && v != "" {
		return v
	}
	if len(def) > 0 {
		return def[0]
	}
	return ""
}

func GetInt(row map[string]any, key string, def int) int {
	if v, ok := row[key].(float64); ok && v > 0 {
		return int(v)
	}
	return def
}

// SetInt / SetStr 写回字段。
func SetInt(row map[string]any, key string, v int) { row[key] = float64(v) }
func SetStr(row map[string]any, key, v string)     { row[key] = v }

// SortRows 按名称排序（展示用）。
func SortRows(rows []map[string]any) {
	sort.Slice(rows, func(i, j int) bool {
		return GetStr(rows[i], "Name") < GetStr(rows[j], "Name")
	})
}
