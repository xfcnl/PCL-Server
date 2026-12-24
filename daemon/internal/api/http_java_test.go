package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJavaEndpoint(t *testing.T) {
	_, h := newModsTestServer(t)

	// 带实例：返回该实例需要的 Java 版本与自动匹配结果
	rec := doReq(t, h, "GET", "/api/java?server=paper1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/java 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	var d struct {
		OK            string           `json:"ok"`
		Installs      []map[string]any `json:"installs"`
		Required      int              `json:"required"`
		RequiredLabel string           `json:"requiredLabel"`
		Selected      string           `json:"selected"`
		Root          string           `json:"root"`
		DownloadBusy  bool             `json:"downloadBusy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if d.OK != "true" || d.Required != 21 || d.RequiredLabel != "Java 21" {
		t.Errorf("Paper 1.21.4 应要求 Java 21，实际 ok=%q required=%d label=%q", d.OK, d.Required, d.RequiredLabel)
	}
	if d.Root == "" {
		t.Error("root（托管目录）不应为空")
	}
	if d.Installs == nil {
		t.Error("installs 应为数组（可为空），不应为 null")
	}
	if d.DownloadBusy {
		t.Error("初始状态 downloadBusy 应为 false")
	}

	// 不带 server：只列 Java，不计算需求
	rec = doReq(t, h, "GET", "/api/java", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"required":0`) {
		t.Errorf("不带 server 应返回 required=0，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// refresh=1 也应正常工作
	rec = doReq(t, h, "GET", "/api/java?server=fabric1&refresh=1", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"requiredLabel":"Java 21"`) {
		t.Errorf("refresh=1 应正常返回，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 不存在的实例
	rec = doReq(t, h, "GET", "/api/java?server=nope", nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "找不到实例") {
		t.Errorf("不存在的实例应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 方法限制
	rec = doReq(t, h, "POST", "/api/java", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/java 应 405，实际 %d", rec.Code)
	}
}

func TestJavaInstallValidation(t *testing.T) {
	_, h := newModsTestServer(t)

	// major 越界 / 缺省：本地校验直接 400，不会触发下载
	for _, body := range []map[string]any{
		{}, {"major": 0}, {"major": 7}, {"major": 31}, {"major": -1},
	} {
		rec := doReq(t, h, "POST", "/api/java/install", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "major") {
			t.Errorf("body=%v 应 400 并提示 major，实际 %d: %s", body, rec.Code, rec.Body.String())
		}
	}
	// 方法限制：GET 不允许
	rec := doReq(t, h, "GET", "/api/java/install?major=21", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/java/install 应 405，实际 %d", rec.Code)
	}
	// 未带令牌应被鉴权拦截（401 JSON）
	req := httptest.NewRequest(http.MethodGet, "/api/java", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized || !strings.Contains(rr.Body.String(), "访问令牌") {
		t.Errorf("未带令牌应 401 并提示访问令牌，实际 %d: %s", rr.Code, rr.Body.String())
	}
}
