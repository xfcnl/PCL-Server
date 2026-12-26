package daemon

import (
	"os"
	"runtime"
	"testing"
	"time"
)

func TestStatsTrackerCPUPercent(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	tr := &statsTracker{}

	// 首次采样：没有基线，CPU 为 0
	if pct := tr.update(100, procSample{cpu: 1.0}, t0); pct != 0 {
		t.Fatalf("首次采样应为 0%%，实际 %v", pct)
	}
	// 2 秒内用了 1 秒 CPU（单核）→ 50%
	if pct := tr.update(100, procSample{cpu: 2.0}, t0.Add(2*time.Second)); pct != 50 {
		t.Fatalf("2 秒内 1 秒 CPU 应为 50%%，实际 %v", pct)
	}
	// 间隔过短（<200ms）：沿用上次百分比，不重算抖动值
	if pct := tr.update(100, procSample{cpu: 2.05}, t0.Add(2*time.Second+50*time.Millisecond)); pct != 50 {
		t.Fatalf("短间隔应沿用上次百分比 50，实际 %v", pct)
	}
	// 多线程：2 秒用 4 秒 CPU → 200%（相对单核）
	if pct := tr.update(100, procSample{cpu: 6.05}, t0.Add(4*time.Second+50*time.Millisecond)); pct != 200 {
		t.Fatalf("2 秒 4 秒 CPU 应为 200%%，实际 %v", pct)
	}
	// 极端跳变受「100 × 逻辑核数」封顶
	huge := procSample{cpu: 6.05 + 1000}
	if pct := tr.update(100, huge, t0.Add(5*time.Second)); pct != float64(runtime.NumCPU())*100 {
		t.Fatalf("超上限应封顶为 %v，实际 %v", float64(runtime.NumCPU())*100, pct)
	}
	// pid 变化：重置基线，首次采样为 0
	if pct := tr.update(200, procSample{cpu: 999}, t0.Add(6*time.Second)); pct != 0 {
		t.Fatalf("pid 变化后首次采样应为 0，实际 %v", pct)
	}
	// 同 pid 但累计 CPU 回退（pid 被复用 / 进程被替换）：不应沿用旧百分比，按 0 计并重建基线
	if pct := tr.update(200, procSample{cpu: 1}, t0.Add(8*time.Second)); pct != 0 {
		t.Fatalf("累计 CPU 回退时应按 0 计，实际 %v", pct)
	}
	if pct := tr.update(200, procSample{cpu: 2}, t0.Add(10*time.Second)); pct != 50 {
		t.Fatalf("重建基线后 2 秒 1 秒 CPU 应为 50%%，实际 %v", pct)
	}
}

func TestParsePsCPUTime(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"0:00", 0, true},
		{"00:01.50", 1.5, true},
		{"1:02:03", 3723, true},
		{"2-01:00:00", 2*86400 + 3600, true},
		{"", 0, false},
		{"abc", 0, false},
		{"1:2:3:4", 0, false},
		{"-1:00", 0, false},
		{"1.2.3:00", 0, false},
	}
	for _, c := range cases {
		got, ok := parsePsCPUTime(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("parsePsCPUTime(%q) = (%v, %v)，期望 (%v, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestManagerStatsSelf(t *testing.T) {
	// 未运行：没有 pid → nil
	if st := NewManager(Config{}).Stats(); st != nil {
		t.Fatalf("未运行的实例 Stats 应为 nil，实际 %+v", st)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台没有进程采样实现")
	}

	m := NewManager(Config{})
	m.pid = os.Getpid() // 同包测试：借用当前测试进程当作运行中的实例
	first := m.Stats()
	if first == nil {
		t.Fatal("运行中的实例应能采样到进程指标")
	}
	if first.RSSBytes <= 0 {
		t.Errorf("RSS 应大于 0，实际 %d", first.RSSBytes)
	}
	if first.SampledAt <= 0 {
		t.Errorf("SampledAt 应为有效时间戳，实际 %d", first.SampledAt)
	}
	if first.CPUPercent < 0 {
		t.Errorf("CPUPercent 不应为负: %v", first.CPUPercent)
	}

	// 紧接着再采样（间隔 < 200ms）：沿用上次百分比，不产生抖动
	second := m.Stats()
	if second == nil {
		t.Fatal("第二次采样不应为 nil")
	}
	if second.CPUPercent != first.CPUPercent {
		t.Errorf("短间隔重采样应沿用上次 CPU 百分比 %v，实际 %v", first.CPUPercent, second.CPUPercent)
	}
}

func TestProcessStatsFor(t *testing.T) {
	if st := ProcessStatsFor(0); st != nil {
		t.Fatalf("pid=0 应返回 nil，实际 %+v", st)
	}
	if st := ProcessStatsFor(1 << 30); st != nil {
		t.Fatalf("不存在的 pid 应返回 nil，实际 %+v", st)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台没有进程采样实现")
	}
	st := ProcessStatsFor(os.Getpid())
	if st == nil || st.RSSBytes <= 0 {
		t.Fatalf("当前进程应能采样到 RSS，实际 %+v", st)
	}
}
