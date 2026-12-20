//go:build !windows

package daemon

// TotalMemoryMB 非 Windows 平台的回退实现（固定 8 GiB 假设）。
func TotalMemoryMB() int64 { return 8192 }
