package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestStatusIncludesResourceFields 验证 /api/status 始终返回 players / playerCount（空数组而非 null），
// 实例未运行时 stats 不出现（omitempty），并保持原有字段。
func TestStatusIncludesResourceFields(t *testing.T) {
	_, h := newModsTestServer(t)

	rec := doReq(t, h, "GET", "/api/status?server=paper1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	// 原有字段仍在
	for _, k := range []string{"status", "pid", "id", "name", "type", "version", "maxRamMb"} {
		if _, ok := resp[k]; !ok {
			t.Errorf("status 响应缺少字段 %q", k)
		}
	}
	// 玩家字段：停止状态为空数组 + 计数 0（必须是 []，不能是 null）
	players, ok := resp["players"]
	if !ok {
		t.Fatal("status 响应缺少 players 字段")
	}
	arr, ok := players.([]any)
	if !ok {
		t.Fatalf("players 应为数组（停止时是 [] 而非 null），实际 %T: %v", players, players)
	}
	if len(arr) != 0 {
		t.Errorf("未运行时在线玩家应为空，实际 %v", arr)
	}
	if cnt, ok := resp["playerCount"].(float64); !ok || cnt != 0 {
		t.Errorf("未运行时 playerCount 应为 0，实际 %v", resp["playerCount"])
	}
	// 未运行 / 无 pid：不返回 stats
	if _, exists := resp["stats"]; exists {
		t.Errorf("停止的实例不应返回 stats，实际 %v", resp["stats"])
	}
	// 原始 JSON 文本里 players 必须是 []，确保前端拿到的是数组
	if !strings.Contains(rec.Body.String(), `"players":[]`) {
		t.Errorf("响应中 players 应序列化为 []，实际: %s", rec.Body.String())
	}

	// 不存在的实例仍是 400
	rec = doReq(t, h, "GET", "/api/status?server=not-exist", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("不存在的实例应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
}
