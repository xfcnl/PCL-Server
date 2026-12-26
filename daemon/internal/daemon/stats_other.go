//go:build !windows && !linux && !darwin

package daemon

// sampleProcess 其它平台暂无实现：资源监控返回「不可用」，不影响启动 / 停止等功能。
func sampleProcess(pid int) (procSample, bool) {
	return procSample{}, false
}
