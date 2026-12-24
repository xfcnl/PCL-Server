package mcp

import (
	"strings"
	"testing"
)

func TestProcPlayersTracking(t *testing.T) {
	rt := NewRuntime()
	p := &Proc{}
	rt.procs["s1"] = p

	if got := rt.Players("s1"); got == nil || len(got) != 0 {
		t.Fatalf("新进程应返回空切片而非 nil，实际 %#v", got)
	}
	if got := rt.Players("missing"); got != nil {
		t.Fatalf("未运行的实例应返回 nil，实际 %#v", got)
	}

	p.observe("[12:00:00] [Server thread/INFO]: Steve joined the game")
	p.observe("[12:00:01 INFO]: Alex joined the game")
	// 聊天里伪造的进服消息不算
	p.observe("[12:00:02 INFO]: <Alex> joined the game")
	if got := rt.Players("s1"); len(got) != 2 || got[0] != "Steve" || got[1] != "Alex" {
		t.Fatalf("在线玩家应为 [Steve Alex]，实际 %v", got)
	}

	// list 结果整体替换
	p.observe("[12:00:03 INFO]: There are 1 of a max of 20 players online: Alex")
	if got := rt.Players("s1"); len(got) != 1 || got[0] != "Alex" {
		t.Fatalf("list 结果应替换玩家列表，实际 %v", got)
	}

	p.observe("[12:00:04 INFO]: Alex left the game")
	if got := rt.Players("s1"); len(got) != 0 {
		t.Fatalf("离开后应为空，实际 %v", got)
	}

	// 返回的是副本
	p.observe("Steve joined the game")
	cp := rt.Players("s1")
	cp[0] = "Hacked"
	if got := rt.Players("s1"); len(got) != 1 || got[0] != "Steve" {
		t.Fatalf("Players 应返回副本，实际 %v", got)
	}
}

func TestDescribeStoppedHasNoResourceLines(t *testing.T) {
	rt := NewRuntime()
	row := map[string]any{
		"Id": "i1", "Name": "paper1", "Type": "Paper", "McVersion": "1.21.4",
		"Directory": t.TempDir(),
	}
	out := Describe(rt, row)
	if !strings.Contains(out, "状态: 已停止") {
		t.Errorf("未运行实例应显示已停止: %s", out)
	}
	if strings.Contains(out, "资源:") || strings.Contains(out, "在线玩家") {
		t.Errorf("未运行实例不应输出资源 / 在线玩家行: %s", out)
	}
}
