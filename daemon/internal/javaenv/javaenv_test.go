package javaenv

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRequiredMajor(t *testing.T) {
	cases := map[string]int{
		"1.21.4": 21, "1.21": 21, "1.21.1": 21, "1.20.6": 21, "1.20.5": 21,
		"1.20.4": 17, "1.20": 17, "1.19.4": 17, "1.18.2": 17,
		"1.17.1": 16,
		"1.16.5": 8, "1.12.2": 8, "1.8.9": 8, "1.7.10": 8,
		"24w14a": 21, "23w14a": 17, "22w13a": 17, "21w13a": 16,
		"1.21.4-pre1": 21,
		"":            0, "paper": 0,
	}
	for mc, want := range cases {
		if got := RequiredMajor(mc); got != want {
			t.Errorf("RequiredMajor(%q) = %d，期望 %d", mc, got, want)
		}
	}
}

func TestParseVersion(t *testing.T) {
	cases := map[string]int{
		"21.0.5": 21, "21": 21, "17.0.12": 17, "1.8.0_412": 8, "1.7.0_80": 7,
		"21-ea": 21, "11.0.24+8": 11, "": 0, "abc": 0,
	}
	for in, want := range cases {
		if got := ParseVersion(in); got != want {
			t.Errorf("ParseVersion(%q) = %d，期望 %d", in, got, want)
		}
	}
}

func TestParseVersionOutput(t *testing.T) {
	cases := []struct {
		out, vendor, version string
	}{
		{"openjdk version \"21.0.5\" 2024-10-15 LTS\nOpenJDK Runtime Environment Temurin-21.0.5+11 (build 21.0.5+11-LTS)\n", "Eclipse Temurin", "21.0.5"},
		{"java version \"1.8.0_412\"\nJava(TM) SE Runtime Environment (build 1.8.0_412-b08)\n", "OpenJDK", "1.8.0_412"},
		{"openjdk version \"17.0.12\" 2024-07-16\nOpenJDK Runtime Environment Microsoft-10377968 (build 17.0.12+7)\n", "Microsoft OpenJDK", "17.0.12"},
		{"openjdk 21.0.5 2024-10-15\nOpenJDK Runtime Environment Zulu21.38+21-CA (build 21.0.5+11)\n", "Azul Zulu", "21.0.5"},
		{"", "OpenJDK", ""},
	}
	for _, c := range cases {
		vendor, ver := ParseVersionOutput(c.out)
		if vendor != c.vendor || ver != c.version {
			t.Errorf("ParseVersionOutput(%q) = (%q, %q)，期望 (%q, %q)", c.out, vendor, ver, c.vendor, c.version)
		}
	}
}

func TestPickFor(t *testing.T) {
	installs := []Installation{
		{Path: "/j8", Major: 8, Version: "1.8.0_412"},
		{Path: "/j17", Major: 17, Version: "17.0.12"},
		{Path: "/j21", Major: 21, Version: "21.0.5"},
	}
	if got := PickFor("1.21.4", installs); got == nil || got.Major != 21 {
		t.Fatalf("1.21.4 应选 Java 21，实际 %+v", got)
	}
	if got := PickFor("1.20.1", installs); got == nil || got.Major != 17 {
		t.Fatalf("1.20.1 应选 Java 17，实际 %+v", got)
	}
	if got := PickFor("1.16.5", installs); got == nil || got.Major != 8 {
		t.Fatalf("1.16.5 应选 Java 8，实际 %+v", got)
	}
	// 没有完全匹配时选高于要求的最小版本：1.20.1 需要 17，只有 21 时退而求其次
	only21 := []Installation{{Path: "/j21", Major: 21}}
	if got := PickFor("1.20.1", only21); got == nil || got.Major != 21 {
		t.Fatalf("仅有 Java 21 时 1.20.1 应接受 21，实际 %+v", got)
	}
	// 低于要求的不接受
	only8 := []Installation{{Path: "/j8", Major: 8}}
	if got := PickFor("1.21.4", only8); got != nil {
		t.Fatalf("只有 Java 8 时 1.21.4 不应匹配，实际 %+v", got)
	}
	// 无法识别的 MC 版本：取最高版本
	if got := PickFor("custom", installs); got == nil || got.Major != 21 {
		t.Fatalf("未知 MC 版本应取最高 Java，实际 %+v", got)
	}
	if PickFor("1.21.4", nil) != nil {
		t.Fatal("空列表应返回 nil")
	}
}

func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallDownloadsAndExtracts(t *testing.T) {
	zipBytes := buildZip(t, map[string]string{
		"jdk-21.0.5+11-jre/bin/" + javaExeName(): "fake-java-binary",
		"jdk-21.0.5+11-jre/release":              "JAVA_VERSION=\"21.0.5\"",
	})
	sum := sha256.Sum256(zipBytes)
	checksum := hex.EncodeToString(sum[:])

	var apiHits, fileHits int
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/assets/latest/21/hotspot":
			apiHits++
			if r.URL.Query().Get("image_type") != "jre" || r.URL.Query().Get("os") != adoptiumOS() || r.URL.Query().Get("architecture") != adoptiumArch() {
				t.Errorf("Adoptium 查询参数不对: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"binary": map[string]any{"package": map[string]any{
					"checksum": checksum, "checksum_type": "sha256",
					"link": srv.URL + "/files/jre21.zip", "name": "OpenJDK21U-jre.zip", "size": len(zipBytes),
				}},
			}})
		case "/files/jre21.zip":
			fileHits++
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase, oldProbe := apiBase, probe
	apiBase = srv.URL
	probe = func(ctx context.Context, exe string) (Installation, bool) {
		if _, err := os.Stat(exe); err != nil {
			return Installation{}, false
		}
		return Installation{Path: exe, Version: "21.0.5", Major: 21, Vendor: "Eclipse Temurin"}, true
	}
	defer func() { apiBase, probe = oldBase, oldProbe }()

	root := t.TempDir()
	t.Setenv("PCL_JAVA_DIR", root)
	ResetDetectCache()
	defer ResetDetectCache()

	inst, err := Install(context.Background(), 21, nil)
	if err != nil {
		t.Fatalf("Install 失败: %v", err)
	}
	if inst.Major != 21 || !inst.Managed {
		t.Fatalf("返回的安装信息不对: %+v", inst)
	}
	wantExe := filepath.Join(root, "java-21", "bin", javaExeName())
	if inst.Path != wantExe {
		t.Errorf("java 路径 = %s，期望 %s", inst.Path, wantExe)
	}
	if b, err := os.ReadFile(wantExe); err != nil || string(b) != "fake-java-binary" {
		t.Errorf("解压内容不对: %q err=%v", string(b), err)
	}
	// release 文件也应保留（同目录）
	if _, err := os.Stat(filepath.Join(root, "java-21", "release")); err != nil {
		t.Errorf("release 文件应随 home 一起放置: %v", err)
	}

	// 再次调用应复用已有安装，不再请求 API
	if _, err := Install(context.Background(), 21, nil); err != nil {
		t.Fatalf("二次 Install 失败: %v", err)
	}
	if apiHits != 1 || fileHits != 1 {
		t.Errorf("第二次应复用托管目录，API 命中 %d 次、文件 %d 次（期望各 1 次）", apiHits, fileHits)
	}
	if Managed(21) == nil {
		t.Error("Managed(21) 应返回安装信息")
	}
	// Managed 列表里应能发现托管 Java（Detect 使用 probe 与托管目录）
	list := Detect(context.Background(), true)
	found := false
	for _, x := range list {
		if x.Major == 21 && x.Managed {
			found = true
		}
	}
	if !found {
		t.Errorf("Detect 应包含托管目录里的 Java 21: %+v", list)
	}
}

func TestInstallChecksumMismatch(t *testing.T) {
	zipBytes := buildZip(t, map[string]string{"jre/bin/" + javaExeName(): "x"})
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/assets/latest/17/hotspot":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"binary": map[string]any{"package": map[string]any{
					"checksum": "deadbeef", "checksum_type": "sha256",
					"link": srv.URL + "/jre17.zip", "name": "jre17.zip", "size": len(zipBytes),
				}},
			}})
		case "/jre17.zip":
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldBase := apiBase
	apiBase = srv.URL
	defer func() { apiBase = oldBase }()

	root := t.TempDir()
	t.Setenv("PCL_JAVA_DIR", root)
	if _, err := Install(context.Background(), 17, nil); err == nil {
		t.Fatal("校验和不匹配时应报错")
	}
	if _, err := os.Stat(filepath.Join(root, "java-17")); err == nil {
		t.Error("校验失败时不应留下 java-17 目录")
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.Name() == ".download-java-17.zip" {
			t.Error("校验失败后临时安装包应被清理")
		}
	}
}

func TestSafeJoinRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	if _, err := safeJoin(root, "../evil.txt"); err == nil {
		t.Fatal("../ 应被拒绝")
	}
	if _, err := safeJoin(root, "a/../../evil.txt"); err == nil {
		t.Fatal("a/../../ 应被拒绝")
	}
	if p, err := safeJoin(root, "jre/bin/"+"x"); err != nil || p == "" {
		t.Fatalf("正常路径不应被拒绝: %v", err)
	}
	// 带恶意条目的 zip 应解压失败且不写出目标文件
	bad := buildZip(t, map[string]string{"../evil-escape.txt": "boom"})
	badPath := filepath.Join(root, "bad.zip")
	if err := os.WriteFile(badPath, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(root, "out")
	_ = os.MkdirAll(dst, 0o755)
	if err := extractZip(badPath, dst); err == nil {
		t.Fatal("含越界路径的 zip 应解压失败")
	}
	if _, err := os.Stat(filepath.Join(root, "evil-escape.txt")); err == nil {
		t.Fatal("越界文件不应被写出")
	}
	_ = fmt.Sprint
}
