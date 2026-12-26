package daemon

import (
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParsePlayerLine(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		before []string
		want   []string
		ok     bool
	}{
		{
			name: "原版进服",
			line: `[12:34:56] [Server thread/INFO]: Steve joined the game`,
			want: []string{"Steve"}, ok: true,
		},
		{
			name: "Paper 格式进服",
			line: `[12:34:56 INFO]: Alex joined the game`,
			want: []string{"Alex"}, ok: true,
		},
		{
			name: "无前缀进服（测试/其它版本）",
			line: `Steve joined the game`,
			want: []string{"Steve"}, ok: true,
		},
		{
			name: "带 ANSI 颜色码",
			line: "\x1b[32m[12:34:56] [Server thread/INFO]: Bob joined the game\x1b[0m",
			want: []string{"Bob"}, ok: true,
		},
		{
			name:   "重复进服不重复加入",
			line:   `[12:34:56] [Server thread/INFO]: Steve joined the game`,
			before: []string{"Steve", "Alex"},
			want:   []string{"Steve", "Alex"}, ok: true,
		},
		{
			name:   "离开游戏（从列表移除）",
			line:   `[12:35:10] [Server thread/INFO]: Steve left the game`,
			before: []string{"Steve", "Alex"},
			want:   []string{"Alex"}, ok: true,
		},
		{
			name:   "离开游戏（大小写不同也移除）",
			line:   `[12:35:10 INFO]: alex left the game`,
			before: []string{"Steve", "Alex"},
			want:   []string{"Steve"}, ok: true,
		},
		{
			name:   "离开不存在的玩家：无变化",
			line:   `[12:35:10 INFO]: Nobody left the game`,
			before: []string{"Steve"},
			want:   []string{"Steve"}, ok: true,
		},
		{
			name:   "聊天里伪造进服消息：不算",
			line:   `[12:34:56] [Server thread/INFO]: <Steve> joined the game`,
			before: []string{"Alex"},
			want:   nil, ok: false,
		},
		{
			name:   "未签名聊天的 [Not Secure] 前缀：不算",
			line:   `[12:34:56 INFO]: [Not Secure] <Steve> joined the game`,
			before: []string{"Alex"},
			want:   nil, ok: false,
		},
		{
			name:   "聊天内容里伪造日志前缀：不算",
			line:   `[12:34:56 INFO]: <Alex> [Server thread/INFO]: Steve joined the game`,
			before: []string{"Alex"},
			want:   nil, ok: false,
		},
		{
			name:   "聊天内容里伪造 list 输出：不算",
			line:   `[12:34:56 INFO]: <Alex> There are 1 of a max of 20 players online: Ghost`,
			before: []string{"Alex"},
			want:   nil, ok: false,
		},
		{
			name:   "list 结果替换列表",
			line:   `[12:36:00] [Server thread/INFO]: There are 2 of a max of 20 players online: Steve, Alex`,
			before: []string{"OldPlayer"},
			want:   []string{"Steve", "Alex"}, ok: true,
		},
		{
			name:   "list 结果为空",
			line:   `[12:36:00 INFO]: There are 0 of a max of 20 players online:`,
			before: []string{"Steve"},
			want:   []string{}, ok: true,
		},
		{
			name:   "旧版 list 格式（2/20）",
			line:   `There are 1/20 players online: Bob`,
			before: nil,
			want:   []string{"Bob"}, ok: true,
		},
		{
			name: "普通日志不匹配",
			line: `[12:34:56] [Server thread/INFO]: Done (3.456s)! For help, type "help"`,
			want: nil, ok: false,
		},
		{
			name: "空行不匹配",
			line: "   ",
			want: nil, ok: false,
		},
		{
			name: "玩家自己发的 /list 指令回显不算",
			line: `[12:36:00 INFO]: Steve issued server command: /list`,
			want: nil, ok: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ParsePlayerLine(c.line, c.before)
			if ok != c.ok {
				t.Fatalf("ok=%v，期望 %v（%q）", ok, c.ok, c.line)
			}
			if !ok {
				return
			}
			if got == nil {
				t.Fatalf("识别成功时不应返回 nil 切片")
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("玩家列表 = %v，期望 %v", got, c.want)
			}
		})
	}
}

func TestPlayersInitialEmpty(t *testing.T) {
	m := NewManager(Config{})
	p := m.Players()
	if p == nil || len(p) != 0 {
		t.Fatalf("新实例应返回空切片而非 nil，实际 %#v", p)
	}
}

// TestReadOutputTracksPlayers 通过 io.Pipe 驱动 readOutput，验证玩家进出与 list 被实时跟踪。
func TestReadOutputTracksPlayers(t *testing.T) {
	m := NewManager(Config{})
	pr, pw := io.Pipe()
	go m.readOutput(pr)
	defer pw.Close()

	waitPlayers := func(want ...string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			got := m.Players()
			if len(got) == len(want) {
				same := true
				for i := range want {
					if got[i] != want[i] {
						same = false
						break
					}
				}
				if same {
					return
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("在线玩家 = %v，期望 %v", got, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	_, _ = io.WriteString(pw, "[12:00:01] [Server thread/INFO]: Steve joined the game\n")
	waitPlayers("Steve")
	_, _ = io.WriteString(pw, "[12:00:02 INFO]: Alex joined the game\n")
	waitPlayers("Steve", "Alex")
	// 聊天里伪造的不算
	_, _ = io.WriteString(pw, "[12:00:03 INFO]: <Alex> joined the game\n")
	time.Sleep(50 * time.Millisecond)
	waitPlayers("Steve", "Alex")
	// list 结果整体替换
	_, _ = io.WriteString(pw, "[12:00:04 INFO]: There are 1 of a max of 20 players online: Alex\n")
	waitPlayers("Alex")
	_, _ = io.WriteString(pw, "[12:00:05 INFO]: Alex left the game\n")
	waitPlayers()

	// 返回值是副本：改它不影响内部状态
	_, _ = io.WriteString(pw, "[12:00:06 INFO]: Steve joined the game\n")
	waitPlayers("Steve")
	cp := m.Players()
	cp[0] = "Hacked"
	if got := m.Players(); len(got) != 1 || got[0] != "Steve" {
		t.Errorf("Players 应返回副本，实际 %v", got)
	}
}

func TestNormalizeConsoleLine(t *testing.T) {
	cases := map[string]string{
		"[12:34:56] [Server thread/INFO]: Steve joined the game":                                           "Steve joined the game",
		"[12:34:56 INFO]: Steve joined the game":                                                           "Steve joined the game",
		"[12:34:56.789 INFO]: Steve joined the game":                                                       "Steve joined the game",
		"[24Dec2026 12:34:56.789] [Server thread/INFO] [minecraft/DedicatedServer]: Steve joined the game": "Steve joined the game",
		"Steve joined the game":                                                                            "Steve joined the game",
		"[Server] Steve joined the game":                                                                   "Steve joined the game",
		"[Not Secure] <Steve> joined the game":                                                             "<Steve> joined the game",
		"[unclosed Steve joined the game":                                                                  "[unclosed Steve joined the game",
	}
	for in, want := range cases {
		if got := normalizeConsoleLine(in); got != want {
			t.Errorf("normalizeConsoleLine(%q) = %q，期望 %q", in, got, want)
		}
	}
}

func TestParsePlayerLineDoesNotMutateInput(t *testing.T) {
	before := make([]string, 1, 4)
	before[0] = "Steve"
	before = before[:1]
	got, ok := ParsePlayerLine("Alex joined the game", before)
	if !ok || strings.Join(got, ",") != "Steve,Alex" {
		t.Fatalf("结果不对: %v %v", got, ok)
	}
	// 原有切片底层数组不应被改写（若共享底层数组且 append 未扩容，before[:1] 仍是 Steve 但会写到索引 1）
	full := before[:cap(before)]
	if full[1] == "Alex" {
		t.Error("ParsePlayerLine 不应向调用方的底层数组写入")
	}
}
