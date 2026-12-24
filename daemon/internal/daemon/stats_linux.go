//go:build linux

package daemon

import (
	"os"
	"strconv"
	"strings"
)

// sampleProcess 从 /proc/<pid>/stat 读取累计 CPU 时间（utime + stime）与内存占用。
func sampleProcess(pid int) (procSample, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procSample{}, false
	}
	s := string(b)
	// 第 2 个字段 comm 放在括号里且可能含空格与括号，从最后一个 ')' 之后开始才是固定列。
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return procSample{}, false
	}
	fields := strings.Fields(s[i+1:])
	// fields[0] 是第 3 个字段 state；第 N 个字段对应 fields[N-3]：
	// utime=14 → fields[11]，stime=15 → fields[12]，vsize=23 → fields[20]，rss=24 → fields[21]（页）
	if len(fields) < 22 {
		return procSample{}, false
	}
	utime, err1 := strconv.ParseFloat(fields[11], 64)
	stime, err2 := strconv.ParseFloat(fields[12], 64)
	if err1 != nil || err2 != nil {
		return procSample{}, false
	}
	vsize, _ := strconv.ParseInt(fields[20], 10, 64)
	rssPages, _ := strconv.ParseInt(fields[21], 10, 64)
	const clkTck = 100 // Linux 用户态 CLK_TCK 固定为 100
	return procSample{
		cpu: (utime + stime) / clkTck,
		rss: rssPages * int64(os.Getpagesize()),
		vms: vsize,
	}, true
}
