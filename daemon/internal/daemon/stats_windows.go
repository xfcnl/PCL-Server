//go:build windows

package daemon

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// processMemoryCountersEx 对应 Win32 PROCESS_MEMORY_COUNTERS_EX（psapi.h）。
type processMemoryCountersEx struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

var (
	// Win7+ 的 kernel32 导出了 K32GetProcessMemoryInfo；老系统或非常规环境退回 psapi.dll。
	procK32GetProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")
	procPsapiGetProcessMemory   = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
)

// sampleProcess 读取进程的累计 CPU 时间（内核 + 用户态，秒）与内存占用（工作集 / 提交大小，字节）。
// 权限不足（受保护进程）或进程已退出时返回 false。
func sampleProcess(pid int) (procSample, bool) {
	// GetProcessTimes 只需 QUERY_LIMITED_INFORMATION；读内存计数需要 VM_READ。
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, uint32(pid))
	if err != nil {
		h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			return procSample{}, false
		}
	}
	defer windows.CloseHandle(h)

	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return procSample{}, false
	}
	s := procSample{cpu: filetimeSeconds(kernel) + filetimeSeconds(user)}
	rss, commit, ok := queryProcessMemory(h)
	if !ok {
		// 只拿得到 CPU、拿不到内存（如受保护进程）：按采样失败处理，避免界面显示「0 MiB」误导
		return procSample{}, false
	}
	s.rss, s.vms = rss, commit
	return s, true
}

// filetimeSeconds 把 FILETIME（100 纳秒为单位）换算成秒。
func filetimeSeconds(ft windows.Filetime) float64 {
	ticks := uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
	return float64(ticks) / 1e7
}

// queryProcessMemory 读取工作集与提交大小（字节）。
func queryProcessMemory(h windows.Handle) (rss, commit int64, ok bool) {
	var mem processMemoryCountersEx
	mem.CB = uint32(unsafe.Sizeof(mem))
	for _, proc := range []*windows.LazyProc{procK32GetProcessMemoryInfo, procPsapiGetProcessMemory} {
		if err := proc.Find(); err != nil {
			continue
		}
		r, _, _ := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&mem)), uintptr(mem.CB))
		if r != 0 {
			return int64(mem.WorkingSetSize), int64(mem.PagefileUsage), true
		}
	}
	return 0, 0, false
}
