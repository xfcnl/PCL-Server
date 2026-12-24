package daemon

import (
	"bytes"
	"regexp"
	"strings"
)

// 玩家在线状态来自服务端控制台输出：
//   - `Steve joined the game` / `Steve left the game`（进出事件，实时）
//   - `There are 2 of a max of 20 players online: Steve, Alex`（list 命令的结果，权威快照）
//
// 只识别英文原版消息；服务端改过日志语言时识别不到，此时可以手动在控制台发 list
// 或等待进出事件（同样不生效）。识别失败不影响其它功能。

var (
	// 允许名字里有非空白字符；具体合法性（如不是 <Steve>）在 apply 前统一校验。
	rePlayerJoined = regexp.MustCompile(`^(\S+) joined the game$`)
	rePlayerLeft   = regexp.MustCompile(`^(\S+) left the game$`)
	// 1.13+：There are 2 of a max of 20 players online: A, B；旧版：There are 2/20 players online: A, B
	rePlayerList = regexp.MustCompile(`^There are (\d+)(?: of a max of \d+|/\d+) players online:?\s*(.*)$`)
	// ANSI 颜色码（部分服务端/插件会给控制台输出上色）
	reANSI = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
)

// ParsePlayerLine 解析一行服务端控制台输出，返回更新后的玩家列表：
//   - 玩家进入 / 离开：在 current 基础上增删；
//   - list 结果：以输出为准整体替换（names 可能为空）；
//   - 其它行：ok=false，调用方保持原列表。
//
// current 不会被修改（返回新切片）。
func ParsePlayerLine(line string, current []string) ([]string, bool) {
	text := normalizeConsoleLine(line)
	if text == "" {
		return nil, false
	}
	// 聊天消息：`<Steve> joined the game`、1.16.4+ 未签名聊天 `[Not Secure] <Steve> ...`，
	// 以及 `[Server] ...` 之类的带标签行，都不是进出事件。
	if strings.HasPrefix(text, "<") || strings.HasPrefix(text, "[") {
		return nil, false
	}
	if m := rePlayerJoined.FindStringSubmatch(text); m != nil {
		return addPlayer(current, m[1]), true
	}
	if m := rePlayerLeft.FindStringSubmatch(text); m != nil {
		return removePlayer(current, m[1]), true
	}
	if m := rePlayerList.FindStringSubmatch(text); m != nil {
		return parsePlayerNames(m[2]), true
	}
	return nil, false
}

// normalizeConsoleLine 去掉 ANSI 颜色码、行首时间戳与日志前缀，只留下消息正文。
//   - `[12:34:56] [Server thread/INFO]: Steve joined the game` → `Steve joined the game`
//   - `[12:34:56 INFO]: Steve joined the game` → `Steve joined the game`
//   - `[24Dec2026 12:34:56.789] [Server thread/INFO] [minecraft/DedicatedServer]: ...` 同样取最后一个 `]: ` 之后
func normalizeConsoleLine(line string) string {
	text := strings.TrimSpace(strings.TrimRight(line, "\r\n"))
	text = reANSI.ReplaceAllString(text, "")
	text = strings.TrimSpace(text)
	// 去掉行首时间戳（方括号或 `[24Dec2026 ...]` 形式）
	if strings.HasPrefix(text, "[") {
		if i := strings.IndexByte(text, ']'); i > 0 {
			// 仅当方括号内像时间戳时才剥掉，避免误伤 `[Server] ...` 这类带标签行
			if looksLikeTimestamp(text[1:i]) {
				text = strings.TrimSpace(text[i+1:])
				// Paper 等格式写成 `[12:34:56 INFO]: ...`，剥掉方括号后还剩一个冒号
				text = strings.TrimSpace(strings.TrimPrefix(text, ":"))
			}
		}
	}
	// 取最后一个日志前缀 `]: ` 之后的正文（兼容 `[Server thread/INFO]: `、`[12:34:56 INFO]: ` 等）
	if i := strings.LastIndex(text, "]: "); i >= 0 {
		text = strings.TrimSpace(text[i+3:])
	}
	return text
}

// looksLikeTimestamp 判断方括号内容是否像日志时间戳（如 `12:34:56`、`12:34:56.789`、
// `12:34:56 INFO`）；`Server thread/INFO` 这类标签返回 false。
func looksLikeTimestamp(s string) bool {
	if s == "" {
		return false
	}
	colon := strings.IndexByte(s, ':')
	if colon < 1 || colon > 2 {
		return false
	}
	for _, r := range s[:colon] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func addPlayer(current []string, name string) []string {
	out := make([]string, len(current))
	copy(out, current)
	for _, p := range out {
		if p == name {
			return out
		}
	}
	return append(out, name)
}

func removePlayer(current []string, name string) []string {
	out := make([]string, 0, len(current))
	for _, p := range current {
		if p == name || strings.EqualFold(p, name) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// parsePlayerNames 解析 `list` 输出里的名字列表（逗号分隔，允许空）。
func parsePlayerNames(s string) []string {
	out := []string{}
	for _, part := range strings.Split(s, ",") {
		name := strings.TrimSpace(part)
		if name == "" || strings.HasPrefix(name, "<") || strings.HasPrefix(name, "[") {
			continue
		}
		out = append(out, name)
	}
	return out
}

// Players 当前在线玩家列表（按进入顺序）。通过控制台输出的进出消息与 list 结果维护；
// 未运行或尚未识别到任何消息时为空切片。
func (m *Manager) Players() []string {
	m.playersMu.Lock()
	defer m.playersMu.Unlock()
	out := make([]string, len(m.players))
	copy(out, m.players)
	return out
}

// setPlayers 覆盖在线玩家列表（启动 / 退出时清空）。
func (m *Manager) setPlayers(list []string) {
	m.playersMu.Lock()
	if list == nil {
		m.players = nil
	} else {
		m.players = append([]string(nil), list...)
	}
	m.playersMu.Unlock()
}

// observePlayerLine 尝试从一行服务端输出更新在线玩家（热路径先做子串预判，避免每行都走正则）。
func (m *Manager) observePlayerLine(line []byte) {
	if !bytes.Contains(line, []byte("joined the game")) &&
		!bytes.Contains(line, []byte("left the game")) &&
		!bytes.Contains(line, []byte("players online")) {
		return
	}
	m.playersMu.Lock()
	defer m.playersMu.Unlock()
	if updated, ok := ParsePlayerLine(string(line), m.players); ok {
		m.players = updated
	}
}
