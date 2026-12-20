// 兼容别名：注册表已迁至 internal/registry，此处保持 mcp 包原有调用写法不变。
package mcp

import (
	"pcldaemon/internal/daemon"
	"pcldaemon/internal/registry"
)

// Store 是注册表类型别名。
type Store = registry.Store

// NewStore 创建注册表。
func NewStore() *Store { return registry.NewStore() }

// GetStr / GetInt / SetStr / SetInt / SortRows 转发注册表包的取值辅助。
var (
	GetStr   = registry.GetStr
	GetInt   = registry.GetInt
	SetStr   = registry.SetStr
	SetInt   = registry.SetInt
	SortRows = registry.SortRows
)

// TotalMemoryMB 转发 daemon 包的物理内存检测。
var TotalMemoryMB = daemon.TotalMemoryMB
