package servertypes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompareDot(t *testing.T) {
	if compareDot("1.21.10", "1.21.4") <= 0 {
		t.Error("1.21.10 应大于 1.21.4")
	}
	if compareDot("54.1.22", "54.1.9") <= 0 {
		t.Error("54.1.22 应大于 54.1.9")
	}
	if compareDot("1.21", "1.21.0") != 0 {
		t.Error("1.21 应等于 1.21.0")
	}
	if compareDot("21.4.161", "21.4.161") != 0 || compareDot("26.4.1.5", "26.4.1.4") <= 0 {
		t.Error("比较结果不对")
	}
}

func TestForgeVersionsAndResolve(t *testing.T) {
	const sha = "c445499201106cd56123029315a8e53228ea677b"
	meta := `<?xml version="1.0" encoding="UTF-8"?>
<metadata><groupId>net.minecraftforge</groupId><artifactId>forge</artifactId><versioning><versions>
<version>1.7.10-10.13.4.1614-1.7.10</version>
<version>1.16.5-36.2.39</version>
<version>1.16.5-36.2.42</version>
<version>1.20.1-47.4.32</version>
<version>1.21.4-54.1.18</version>
<version>1.21.4-54.1.22</version>
<version>26.4.1-68.0.1</version>
</versions></versioning></metadata>`
	promo := `{"homepage":"x","promos":{"1.21.4-recommended":"54.1.18","1.21.4-latest":"54.1.22","1.20.1-recommended":"47.4.32","26.4.1-latest":"68.0.1"}}`

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/forge/maven-metadata.xml":
			_, _ = w.Write([]byte(meta))
		case r.URL.Path == "/forge/promotions_slim.json":
			_, _ = w.Write([]byte(promo))
		case r.URL.Path == "/forge/1.21.4-54.1.22/forge-1.21.4-54.1.22-installer.jar.sha1":
			_, _ = w.Write([]byte(sha + "  forge-1.21.4-54.1.22-installer.jar\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldMaven, oldPromo := forgeMavenBase, forgePromoURL
	forgeMavenBase = srv.URL + "/forge"
	forgePromoURL = srv.URL + "/forge/promotions_slim.json"
	defer func() { forgeMavenBase, forgePromoURL = oldMaven, oldPromo }()

	ctx := context.Background()

	// 版本列表：按 MC 家族分组，新→旧，最新项带徽标
	groups, err := forgeVersions(ctx)
	if err != nil {
		t.Fatalf("forgeVersions: %v", err)
	}
	if len(groups) < 3 || groups[0].Title != "26.4" {
		t.Fatalf("分组顺序不对: %+v", groups)
	}
	var mcOf1214, badge string
	gotMC := map[string]bool{}
	for _, g := range groups {
		for _, it := range g.Items {
			gotMC[it.Version] = true
			if it.Version == "1.21.4" && g.Title == "1.21" {
				mcOf1214, badge = it.Version, it.Badge
			}
		}
	}
	for _, want := range []string{"1.21.4", "1.20.1", "1.16.5", "1.7.10", "26.4.1"} {
		if !gotMC[want] {
			t.Errorf("版本列表缺少 MC %s: %+v", want, groups)
		}
	}
	if mcOf1214 == "" || badge != "" {
		// 最新徽标只给全表第一项（26.4.1），不重复给 1.21.4
		if groups[0].Items[0].Version != "26.4.1" || groups[0].Items[0].Badge != "最新" {
			t.Errorf("最新徽标应落在 26.4.1 上: %+v", groups[0].Items[0])
		}
	}
	if strings.Contains(sortItems(groups), "1.21.4-54.1.22") {
		t.Errorf("列表项应是 MC 版本号而不是 maven 全名: %s", sortItems(groups))
	}

	// latest → promotions 的 latest
	dl, err := forgeResolve(ctx, "1.21.4", "latest")
	if err != nil {
		t.Fatalf("forgeResolve latest: %v", err)
	}
	if !dl.Installer || !strings.HasSuffix(dl.URL, "/forge/1.21.4-54.1.22/forge-1.21.4-54.1.22-installer.jar") {
		t.Errorf("latest 解析结果不对: %+v", dl)
	}
	if dl.SHA1 != sha {
		t.Errorf("SHA1 = %q，期望 %q", dl.SHA1, sha)
	}
	// recommended → promotions 的 recommended
	dl, err = forgeResolve(ctx, "1.21.4", "recommended")
	if err != nil || !strings.HasSuffix(dl.URL, "forge-1.21.4-54.1.18-installer.jar") {
		t.Errorf("recommended 解析结果不对: %+v err=%v", dl, err)
	}
	// 空 build 等同 recommended（更稳的默认值）
	dl, err = forgeResolve(ctx, "1.21.4", "")
	if err != nil || !strings.HasSuffix(dl.URL, "forge-1.21.4-54.1.18-installer.jar") {
		t.Errorf("空 build 应取 recommended: %+v err=%v", dl, err)
	}
	// 显式指定 Forge 版本
	dl, err = forgeResolve(ctx, "1.21.4", "54.1.18")
	if err != nil || !strings.HasSuffix(dl.URL, "forge-1.21.4-54.1.18-installer.jar") || !dl.Installer {
		t.Errorf("显式版本解析结果不对: %+v err=%v", dl, err)
	}
	// 没有 promotion 记录的旧版本：从 maven 元数据兜底取最高
	dl, err = forgeResolve(ctx, "1.16.5", "latest")
	if err != nil || !strings.HasSuffix(dl.URL, "forge-1.16.5-36.2.42-installer.jar") {
		t.Errorf("promotion 缺失时应从元数据取最高构建: %+v err=%v", dl, err)
	}
	// 不存在的 MC 版本
	if _, err := forgeResolve(ctx, "1.15.2", "latest"); err == nil {
		t.Error("没有 Forge 构建的 MC 版本应报错")
	}
	// 非法版本号
	if _, err := forgeResolve(ctx, "1.21.4", "../../evil"); err == nil {
		t.Error("非法 Forge 版本号应报错")
	}
}

func sortItems(groups []Group) string {
	var sb strings.Builder
	for _, g := range groups {
		for _, it := range g.Items {
			sb.WriteString(it.Version + " ")
		}
	}
	return sb.String()
}

func TestNeoForgeMapping(t *testing.T) {
	mcCases := map[string]string{
		"21.4.161":        "1.21.4",
		"21.0.167":        "1.21",
		"20.2.93":         "1.20.2",
		"20.4.253":        "1.20.4",
		"20.6.144":        "1.20.6",
		"21.1.119":        "1.21.1",
		"26.4.1.5":        "26.4.1",
		"26.4.0.12":       "26.4",
		"26.1.0.33-alpha": "26.1",
		"21.4.0-beta":     "1.21.4",
	}
	for in, want := range mcCases {
		got, ok := neoforgeMC(in)
		if !ok || got != want {
			t.Errorf("neoforgeMC(%q) = (%q, %v)，期望 %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "1.20.1-47.1.5", "0.25w14craftmine.3", "abc", "21.4"} {
		if got, ok := neoforgeMC(bad); ok {
			t.Errorf("neoforgeMC(%q) 应失败，实际返回 %q", bad, got)
		}
	}

	prefixCases := map[string][]string{
		"1.21.4": {"21.4."},
		"1.21":   {"21.0."},
		"26.4.1": {"26.4.1."},
		"1.20.1": {"1.20.1-"},
	}
	for mc, want := range prefixCases {
		got := neoforgePrefixes(mc)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("neoforgePrefixes(%q) = %v，期望 %v", mc, got, want)
		}
	}
}

func TestNeoForgeVersionsAndResolve(t *testing.T) {
	meta := `<?xml version="1.0" encoding="UTF-8"?>
<metadata><groupId>net.neoforged</groupId><artifactId>neoforge</artifactId><versioning><versions>
<version>0.25w14craftmine.3</version>
<version>20.2.93</version>
<version>20.4.253</version>
<version>21.0.167</version>
<version>21.4.0-beta</version>
<version>21.4.1-beta</version>
<version>21.4.161</version>
<version>26.1.0.33-alpha</version>
<version>26.4.0.12</version>
<version>26.4.1.5</version>
</versions></versioning></metadata>`

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/maven/net/neoforged/neoforge/maven-metadata.xml" || r.URL.Path == "/maven/maven-metadata.xml" {
			_, _ = w.Write([]byte(meta))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	oldBMCL, oldMaven := neoforgeBMCLBase, neoforgeMavenBase
	neoforgeBMCLBase = srv.URL
	neoforgeMavenBase = srv.URL + "/maven"
	defer func() { neoforgeBMCLBase, neoforgeMavenBase = oldBMCL, oldMaven }()

	ctx := context.Background()

	groups, err := neoforgeVersions(ctx)
	if err != nil {
		t.Fatalf("neoforgeVersions: %v", err)
	}
	if len(groups) == 0 || groups[0].Title != "26.4" {
		t.Fatalf("分组顺序不对: %+v", groups)
	}
	got := map[string]bool{}
	var items121 []string
	for _, g := range groups {
		for _, it := range g.Items {
			got[it.Version] = true
			if g.Title == "1.21" {
				items121 = append(items121, it.Version)
			}
		}
	}
	// alpha/beta 不应出现在列表里
	for _, hidden := range []string{"1.21.4-beta", "26.1.0-alpha"} {
		if got[hidden] {
			t.Errorf("预发布版本不应出现在列表: %s", hidden)
		}
	}
	for _, want := range []string{"1.21.4", "1.21", "1.20.4", "1.20.2", "26.4", "26.4.1"} {
		if !got[want] {
			t.Errorf("版本列表缺少 %s: %+v", want, groups)
		}
	}
	if len(items121) != 2 || items121[0] != "1.21.4" || items121[1] != "1.21" {
		t.Errorf("1.21 家族应只有 1.21.4、1.21 且新的在前: %v", items121)
	}

	// latest：1.21.4 → 最高稳定版 21.4.161（不是 beta）
	dl, err := neoforgeResolve(ctx, "1.21.4", "latest")
	if err != nil {
		t.Fatalf("neoforgeResolve: %v", err)
	}
	if !dl.Installer || dl.URL != srv.URL+"/neoforge/version/21.4.161/download/installer" {
		t.Errorf("latest 解析结果不对: %+v", dl)
	}
	// 21.4.161 在预置表里：应直接带出 SHA-256（离线可用，不依赖 sidecar）
	if pin := neoforgePinnedSHA256["21.4.161"]; len(pin) != 64 || dl.SHA256 != pin {
		t.Errorf("21.4.161 应命中预置 SHA-256 %q，实际 %q", pin, dl.SHA256)
	}
	// 1.21 → 21.0.167
	dl, err = neoforgeResolve(ctx, "1.21", "")
	if err != nil || !strings.HasSuffix(dl.URL, "/neoforge/version/21.0.167/download/installer") {
		t.Errorf("1.21 解析结果不对: %+v err=%v", dl, err)
	}
	// 显式指定 beta 版本也可以
	dl, err = neoforgeResolve(ctx, "1.21.4", "21.4.1-beta")
	if err != nil || !strings.HasSuffix(dl.URL, "/neoforge/version/21.4.1-beta/download/installer") {
		t.Errorf("显式版本解析结果不对: %+v err=%v", dl, err)
	}
	// 新版本号体系 26.4.1 → 26.4.1.5
	dl, err = neoforgeResolve(ctx, "26.4.1", "latest")
	if err != nil || !strings.HasSuffix(dl.URL, "/neoforge/version/26.4.1.5/download/installer") {
		t.Errorf("26.4.1 解析结果不对: %+v err=%v", dl, err)
	}
	// 26.4 → 26.4.0.12（不能误配 26.4.1 的 26.4.1.5）
	dl, err = neoforgeResolve(ctx, "26.4", "latest")
	if err != nil || !strings.HasSuffix(dl.URL, "/neoforge/version/26.4.0.12/download/installer") {
		t.Errorf("26.4 解析结果不对: %+v err=%v", dl, err)
	}
	// 1.20.1 旧工件不支持
	if _, err := neoforgeResolve(ctx, "1.20.1", "latest"); err == nil || !strings.Contains(err.Error(), "1.20.1") {
		t.Errorf("1.20.1 应给出明确提示: %v", err)
	}
	// 没有构建的版本
	if _, err := neoforgeResolve(ctx, "1.19.4", "latest"); err == nil {
		t.Error("没有 NeoForge 构建的 MC 版本应报错")
	}
	// 非法版本号
	if _, err := neoforgeResolve(ctx, "1.21.4", "x/y"); err == nil {
		t.Error("非法 NeoForge 版本号应报错")
	}

	// 没有 BMCL 镜像时回退官方 maven 地址与元数据
	neoforgeBMCLBase = ""
	meta = `<?xml version="1.0" encoding="UTF-8"?><metadata><versioning><versions><version>21.4.161</version></versions></versioning></metadata>`
	dl, err = neoforgeResolve(ctx, "1.21.4", "latest")
	if err != nil {
		t.Fatalf("回退官方源失败: %v", err)
	}
	if dl.URL != srv.URL+"/maven/21.4.161/neoforge-21.4.161-installer.jar" {
		t.Errorf("回退官方源 URL 不对: %s", dl.URL)
	}
}

func TestNeoForgeChecksumSidecar(t *testing.T) {
	const (
		sha256Hex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		sha1Hex   = "0123456789abcdef0123456789abcdef01234567"
	)
	meta := `<?xml version="1.0" encoding="UTF-8"?>
<metadata><versioning><versions>
<version>21.9.1</version>
<version>21.9.2</version>
<version>21.9.3</version>
</versions></versioning></metadata>`
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/maven/net/neoforged/neoforge/maven-metadata.xml", "/maven/maven-metadata.xml":
			_, _ = w.Write([]byte(meta))
		// 21.9.1：只有 sha256（BMCL 代理路径）
		case "/maven/net/neoforged/neoforge/21.9.3/neoforge-21.9.3-installer.jar.sha256":
			_, _ = w.Write([]byte(sha256Hex + "  neoforge-21.9.3-installer.jar\n"))
		case "/maven/net/neoforged/neoforge/21.9.2/neoforge-21.9.2-installer.jar.sha1":
			_, _ = w.Write([]byte(sha1Hex + "\n"))
		// 21.9.2：BMCL 代理没有，只有官方 maven 的 sha1
		case "/maven/21.9.2/neoforge-21.9.2-installer.jar.sha1":
			_, _ = w.Write([]byte(sha1Hex + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBMCL, oldMaven := neoforgeBMCLBase, neoforgeMavenBase
	neoforgeBMCLBase = srv.URL
	neoforgeMavenBase = srv.URL + "/maven"
	defer func() { neoforgeBMCLBase, neoforgeMavenBase = oldBMCL, oldMaven }()

	ctx := context.Background()

	// latest → 21.9.3（不在预置表）：在线拉取 BMCL 代理的 .sha256（优先于 sha1）
	dl, err := neoforgeResolve(ctx, "1.21.9", "latest")
	if err != nil {
		t.Fatalf("resolve latest(21.9.3): %v", err)
	}
	if dl.URL != srv.URL+"/neoforge/version/21.9.3/download/installer" {
		t.Fatalf("latest 应选 21.9.3，实际 %s", dl.URL)
	}
	if dl.SHA256 != sha256Hex || dl.SHA1 != "" {
		t.Errorf("21.9.3 应带出在线 sha256（优先于 sha1），实际 SHA256=%q SHA1=%q", dl.SHA256, dl.SHA1)
	}

	// 21.9.2：BMCL 代理没有校验文件，只有官方 maven 的 sha1 → 回退 sha1
	dl, err = neoforgeResolve(ctx, "1.21.9", "21.9.2")
	if err != nil {
		t.Fatalf("resolve 21.9.2: %v", err)
	}
	if dl.SHA256 != "" || dl.SHA1 != sha1Hex {
		t.Errorf("21.9.2 应回退到官方 sha1，实际 SHA256=%q SHA1=%q", dl.SHA256, dl.SHA1)
	}

	// 21.9.1：没有任何校验文件 → 不报错、不带校验值（按无校验下载）
	dl, err = neoforgeResolve(ctx, "1.21.9", "21.9.1")
	if err != nil {
		t.Fatalf("resolve 21.9.1: %v", err)
	}
	if dl.SHA256 != "" || dl.SHA1 != "" || dl.URL == "" {
		t.Errorf("21.9.1 无校验文件时应仍返回 URL、校验值为空，实际 %+v", dl)
	}
}
