package daemon

import (
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProcessStats 单个实例进程的资源占用快照（CPU / 内存）。
// CPUPercent 是相对单核的百分比（多线程进程可超过 100，上限为 100 × 逻辑核数）；
// 首次采样没有历史基线，CPUPercent 为 0，第二次起才准确。
type ProcessStats struct {
	CPUPercent float64 `json:"cpuPercent"`
	RSSBytes   int64   `json:"rssBytes"`  // 常驻内存（工作集），字节
	VMSBytes   int64   `json:"vmsBytes"`  // 虚拟内存（Windows 为提交大小），字节
	SampledAt  int64   `json:"sampledAt"` // 采样时间，Unix 毫秒
}

// procSample 一次原始采样结果：累计 CPU 时间（用户态 + 内核态，秒）与内存（字节）。
// 平台实现在 stats_windows.go / stats_linux.go / stats_darwin.go 中提供 sampleProcess。
type procSample struct {
	cpu float64
	rss int64
	vms int64
}

// statsTracker 记住上一次采样，用来把「累计 CPU 时间」换算成「区间 CPU 百分比」。
// 调用方需自行加锁；同一时刻只属于一个 pid，pid 变化时自动重置基线。
type statsTracker struct {
	pid     int
	has     bool
	last    procSample
	lastAt  time.Time
	lastPct float64
}

// minSampleGap 两次采样间隔小于它时不做差分（直接沿用上次百分比），避免高频轮询算出抖动值。
const minSampleGap = 200 * time.Millisecond

// update 用新采样更新基线并返回区间 CPU 百分比（未取整）。
func (t *statsTracker) update(pid int, raw procSample, now time.Time) float64 {
	if t.pid != pid {
		t.pid, t.has, t.lastPct = pid, false, 0
	}
	pct := 0.0
	if t.has {
		dt := now.Sub(t.lastAt).Seconds()
		switch {
		case dt >= minSampleGap.Seconds() && raw.cpu >= t.last.cpu:
			pct = (raw.cpu - t.last.cpu) / dt * 100
			if max := float64(runtime.NumCPU()) * 100; pct > max {
				pct = max
			}
		case raw.cpu < t.last.cpu:
			// 累计 CPU 时间回退：进程已被替换（pid 被复用），丢弃旧基线，本次按 0 计
			pct = 0
		default:
			// 采样间隔太短：沿用上次百分比，避免高频轮询算出抖动值
			pct = t.lastPct
		}
	}
	t.last, t.lastAt, t.has, t.lastPct = raw, now, true, pct
	return pct
}

// Stats 返回本实例进程的资源占用快照；未运行或采样失败返回 nil。
// 每次调用都会采样一次（状态轮询约 2 秒一次，开销可忽略）。
func (m *Manager) Stats() *ProcessStats {
	pid := m.Pid()
	if pid == 0 {
		return nil
	}
	raw, ok := sampleProcess(pid)
	if !ok {
		return nil
	}
	now := time.Now()
	m.statMu.Lock()
	pct := m.stat.update(pid, raw, now)
	m.statMu.Unlock()
	return &ProcessStats{
		CPUPercent: math.Round(pct*10) / 10,
		RSSBytes:   raw.rss,
		VMSBytes:   raw.vms,
		SampledAt:  now.UnixMilli(),
	}
}

// pidStats 供 ProcessStatsFor 使用的进程采样基线表（按 pid）。
var (
	pidStatsMu sync.Mutex
	pidStats   = map[int]*statsTracker{}
)

// ProcessStatsFor 返回任意进程的资源占用快照（按 pid 记忆上次采样以计算 CPU 百分比）。
// 供不持有 Manager 的调用方（如 MCP）使用；进程不存在或退出时返回 nil。
func ProcessStatsFor(pid int) *ProcessStats {
	if pid <= 0 {
		return nil
	}
	raw, ok := sampleProcess(pid)
	if !ok {
		return nil
	}
	now := time.Now()
	pidStatsMu.Lock()
	t := pidStats[pid]
	if t == nil {
		if len(pidStats) > 64 {
			// 实例数量有限，表过大说明积压了旧 pid，直接清空重来
			pidStats = map[int]*statsTracker{}
		}
		t = &statsTracker{}
		pidStats[pid] = t
	}
	pct := t.update(pid, raw, now)
	pidStatsMu.Unlock()
	return &ProcessStats{
		CPUPercent: math.Round(pct*10) / 10,
		RSSBytes:   raw.rss,
		VMSBytes:   raw.vms,
		SampledAt:  now.UnixMilli(),
	}
}

// parsePsCPUTime 解析 ps 的 TIME 列：[[dd-]hh:]mm:ss[.ss]（macOS / 类 Unix 回退实现用）。
func parsePsCPUTime(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	days := 0.0
	if i := strings.IndexByte(s, '-'); i >= 0 {
		d, ok := parseUintFloat(s[:i])
		if !ok {
			return 0, false
		}
		days = d
		s = s[i+1:]
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	total := 0.0
	for _, p := range parts {
		v, ok := parseUintFloat(p)
		if !ok {
			return 0, false
		}
		total = total*60 + v
	}
	return days*86400 + total, true
}

// parseUintFloat 解析非负小数（只接受数字与一个小数点，拒绝符号 / 空串 / NaN）。
func parseUintFloat(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	dot := false
	for _, r := range s {
		if r == '.' && !dot {
			dot = true
			continue
		}
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
