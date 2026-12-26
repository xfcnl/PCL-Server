//go:build darwin

package daemon

import (
	"os/exec"
	"strconv"
	"strings"
)

// sampleProcess macOS 没有 /proc，回退到 ps：TIME 是累计 CPU 时间，RSS / VSZ 单位 KB。
// ps 的 TIME 精度到秒，对 2 秒一次的状态轮询够用。
func sampleProcess(pid int) (procSample, bool) {
	out, err := exec.Command("ps", "-o", "time=,rss=,vsz=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return procSample{}, false
	}
	fields := strings.Fields(string(out))
	if len(fields) < 3 {
		return procSample{}, false
	}
	cpu, ok := parsePsCPUTime(fields[0])
	if !ok {
		return procSample{}, false
	}
	rssKB, _ := strconv.ParseInt(fields[1], 10, 64)
	vszKB, _ := strconv.ParseInt(fields[2], 10, 64)
	return procSample{cpu: cpu, rss: rssKB * 1024, vms: vszKB * 1024}, true
}
