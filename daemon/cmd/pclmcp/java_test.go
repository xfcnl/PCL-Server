package main

import (
	"context"
	"strings"
	"testing"
)

func TestMCPInstallJavaValidation(t *testing.T) {
	s, _ := newModsTestServer(t)
	ctx := context.Background()

	// 非法主版本：本地校验直接报错，不触发网络下载
	for _, major := range []float64{0, 7, 31, -1} {
		text, isErr := s.route(ctx, "install_java", map[string]any{"major": major})
		if !isErr || !strings.Contains(text, "major") {
			t.Errorf("install_java(major=%v) 应报参数错误: isErr=%v %s", major, isErr, text)
		}
	}
	// 缺 major 参数
	if text, isErr := s.route(ctx, "install_java", map[string]any{}); !isErr || !strings.Contains(text, "major") {
		t.Errorf("缺少 major 应报错: isErr=%v %s", isErr, text)
	}
}

func TestMCPToolSpecsIncludeJava(t *testing.T) {
	want := map[string]bool{"install_java": false}
	for _, spec := range toolSpecs() {
		if _, ok := want[spec.Name]; ok {
			want[spec.Name] = true
			if spec.Description == "" || spec.InputSchema == nil {
				t.Errorf("工具 %s 缺少描述或 schema", spec.Name)
			}
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("工具列表缺少 %s", name)
		}
	}
}
