package servertypes

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Forge / NeoForge 没有可直接下载的 server.jar：
// 需要先下载官方安装器（installer jar），再用 Java 运行 `--installServer`，
// 由安装器生成 libraries/ 与启动参数文件（libraries/.../win_args.txt 或 unix_args.txt）。
// Resolve 返回的 Download.Installer=true，调用方需走「安装器流程」。

// 以下地址为包级变量，便于测试替换。
var (
	forgeMavenBase    = "https://maven.minecraftforge.net/net/minecraftforge/forge"
	forgePromoURL     = "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json"
	neoforgeBMCLBase  = "https://bmclapi2.bangbang93.com"
	neoforgeMavenBase = "https://maven.neoforged.net/releases/net/neoforged/neoforge"
)

var versionTokenRe = regexp.MustCompile(`^[0-9A-Za-z._+-]+$`)

// getText 拉取文本资源（maven 元数据、.sha1 等）。
func getText(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.3")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求失败 %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, url)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// mavenMetadata maven-metadata.xml 里只关心版本列表。
type mavenMetadata struct {
	Versions []string `xml:"versioning>versions>version"`
}

// fetchMavenVersions 依次尝试多个 maven-metadata.xml 地址（镜像优先，官方回退）。
// 每个地址最多尝试 2 次、单次 12 秒超时：镜像偶尔重定向抖动时不至于直接掉到慢源上干等。
func fetchMavenVersions(ctx context.Context, urls ...string) ([]string, error) {
	var lastErr error
	for _, u := range urls {
		for attempt := 0; attempt < 2; attempt++ {
			tctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			txt, err := getText(tctx, u)
			cancel()
			if err != nil {
				lastErr = err
				continue
			}
			var m mavenMetadata
			if xerr := xml.Unmarshal([]byte(txt), &m); xerr != nil {
				lastErr = fmt.Errorf("解析 maven 元数据失败: %v", xerr)
				break
			}
			if len(m.Versions) > 0 {
				return m.Versions, nil
			}
			lastErr = fmt.Errorf("maven 元数据为空: %s", u)
			break
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("没有可用的 maven 源")
	}
	return nil, lastErr
}

// compareDot 按点分段比较版本号（数字段按数值比较，"1.21.10" > "1.21.4"）。
func compareDot(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		x, y := "0", "0"
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		if xerr == nil && yerr == nil {
			if xn != yn {
				if xn < yn {
					return -1
				}
				return 1
			}
			continue
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// groupMCVersions 把 MC 版本号列表整理成界面用的分组（按次版本分族，新→旧，最新项带「最新」徽标）。
// 分组标题取前两段（1.21.4 → 族 "1.21"，26.4.1 → 族 "26.4"）。
func groupMCVersions(mcs []string) []Group {
	seen := map[string]bool{}
	var list []string
	for _, m := range mcs {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool { return compareDot(list[i], list[j]) > 0 })

	var groups []Group
	famIndex := map[string]int{}
	for _, m := range list {
		parts := strings.SplitN(m, ".", 3)
		fam := parts[0]
		if len(parts) >= 2 {
			fam = parts[0] + "." + parts[1]
		}
		gi, ok := famIndex[fam]
		if !ok {
			gi = len(groups)
			famIndex[fam] = gi
			groups = append(groups, Group{Title: fam})
		}
		it := Item{Version: m}
		if gi == 0 && len(groups[0].Items) == 0 {
			it.Badge = "最新"
		}
		groups[gi].Items = append(groups[gi].Items, it)
	}
	return groups
}

// ---------- Forge（maven 元数据 + promotions_slim.json） ----------

// splitForgeVersion 把 "1.21.4-54.1.22" 拆成 MC 版本与 Forge 版本；
// 旧式带后缀的（如 "1.7.10-10.13.4.1614-1.7.10"）只取前两段。
func splitForgeVersion(v string) (mc, forge string, ok bool) {
	parts := strings.Split(v, "-")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	mc, forge = parts[0], parts[1]
	segs := strings.Split(mc, ".")
	if len(segs) < 2 {
		return "", "", false
	}
	for _, seg := range segs {
		if seg == "" {
			return "", "", false
		}
		if _, err := strconv.Atoi(seg); err != nil {
			return "", "", false
		}
	}
	return mc, forge, true
}

func forgeVersions(ctx context.Context) ([]Group, error) {
	vers, err := fetchMavenVersions(ctx, forgeMavenBase+"/maven-metadata.xml")
	if err != nil {
		return nil, fmt.Errorf("获取 Forge 版本列表失败: %v", err)
	}
	var mcs []string
	for _, v := range vers {
		if mc, _, ok := splitForgeVersion(v); ok {
			mcs = append(mcs, mc)
		}
	}
	groups := groupMCVersions(mcs)
	if len(groups) == 0 {
		return nil, fmt.Errorf("Forge 版本列表为空")
	}
	return groups, nil
}

// forgePromotions 读取各 MC 版本的推荐 / 最新 Forge 版本；失败时返回空表（调用方会退回数字比较）。
func forgePromotions(ctx context.Context) map[string]string {
	txt, err := getText(ctx, forgePromoURL)
	if err != nil {
		return map[string]string{}
	}
	var p struct {
		Promos map[string]string `json:"promos"`
	}
	if err := json.Unmarshal([]byte(txt), &p); err != nil || p.Promos == nil {
		return map[string]string{}
	}
	return p.Promos
}

// forgeHighest 从 maven 元数据里找某 MC 版本下的最高 Forge 版本（没有 promotion 记录时兜底）。
func forgeHighest(ctx context.Context, mcVersion string) (string, error) {
	vers, err := fetchMavenVersions(ctx, forgeMavenBase+"/maven-metadata.xml")
	if err != nil {
		return "", err
	}
	best := ""
	for _, v := range vers {
		mc, forge, ok := splitForgeVersion(v)
		if !ok || mc != mcVersion {
			continue
		}
		if best == "" || compareDot(forge, best) > 0 {
			best = forge
		}
	}
	return best, nil
}

func forgeResolve(ctx context.Context, mcVersion, build string) (Download, error) {
	mcVersion = strings.TrimSpace(mcVersion)
	build = strings.TrimSpace(build)
	if mcVersion == "" {
		return Download{}, fmt.Errorf("缺少 Minecraft 版本")
	}
	if !versionTokenRe.MatchString(mcVersion) {
		return Download{}, fmt.Errorf("非法的 Minecraft 版本号: %q", mcVersion)
	}

	forge := ""
	switch strings.ToLower(build) {
	case "", "recommended", "latest":
		// 空 / recommended：优先推荐版（更稳）；latest：优先最新版。缺哪个用另一个兜底。
		promos := forgePromotions(ctx)
		preferLatest := strings.EqualFold(build, "latest")
		if preferLatest {
			forge = promos[mcVersion+"-latest"]
			if forge == "" {
				forge = promos[mcVersion+"-recommended"]
			}
		} else {
			forge = promos[mcVersion+"-recommended"]
			if forge == "" {
				forge = promos[mcVersion+"-latest"]
			}
		}
		if forge == "" {
			// 没有 promotion 记录（很老的版本或新版本）：从 maven 元数据里取最高构建
			highest, err := forgeHighest(ctx, mcVersion)
			if err != nil {
				return Download{}, fmt.Errorf("Forge 没有适配 MC %s 的构建（%v）", mcVersion, err)
			}
			if highest == "" {
				return Download{}, fmt.Errorf("Forge 没有适配 MC %s 的构建", mcVersion)
			}
			forge = highest
		}
	default:
		forge = build
	}

	if !versionTokenRe.MatchString(forge) || strings.Contains(forge, "/") {
		return Download{}, fmt.Errorf("非法的 Forge 版本号: %q", forge)
	}
	u := fmt.Sprintf("%s/%s-%s/forge-%s-%s-installer.jar", forgeMavenBase, mcVersion, forge, mcVersion, forge)
	sha1 := ""
	if txt, err := getText(ctx, u+".sha1"); err == nil {
		if fields := strings.Fields(txt); len(fields) > 0 && len(fields[0]) == 40 {
			sha1 = fields[0]
		}
	}
	return Download{URL: u, SHA1: sha1, Installer: true}, nil
}

// ---------- NeoForge（maven 元数据：BMCLAPI 代理优先，官方回退） ----------

func neoforgeMetadataURLs() []string {
	urls := []string{}
	if neoforgeBMCLBase != "" {
		urls = append(urls, strings.TrimRight(neoforgeBMCLBase, "/")+"/maven/net/neoforged/neoforge/maven-metadata.xml")
	}
	urls = append(urls, strings.TrimRight(neoforgeMavenBase, "/")+"/maven-metadata.xml")
	return urls
}

// isStableNeoForge 过滤 alpha / beta / snapshot / rc 等预发布版本。
func isStableNeoForge(v string) bool {
	l := strings.ToLower(v)
	return !(strings.Contains(l, "alpha") || strings.Contains(l, "beta") ||
		strings.Contains(l, "snapshot") || strings.Contains(l, "rc"))
}

// neoforgeMC 把 NeoForge 版本号映射回 Minecraft 版本：
//   - 21.4.161 → 1.21.4；21.0.167 → 1.21；20.2.93 → 1.20.2
//   - 26.4.1.5 → 26.4.1；26.4.0.12 → 26.4（NeoForge 对两段式 MC 版本补了 .0 段，
//     而官方 MC 版本号是 26.4 / 26.3，不能带 .0，否则实例 MC 版本与 Modrinth 对不上）
func neoforgeMC(v string) (string, bool) {
	core := v
	if i := strings.IndexAny(core, "-+"); i >= 0 {
		core = core[:i]
	}
	parts := strings.Split(core, ".")
	if len(parts) < 3 {
		return "", false
	}
	a, errA := strconv.Atoi(parts[0])
	b, errB := strconv.Atoi(parts[1])
	c, errC := strconv.Atoi(parts[2])
	if errA != nil || errB != nil || errC != nil || a <= 0 {
		return "", false
	}
	switch {
	case a == 20 || a == 21:
		if b == 0 {
			return "1." + strconv.Itoa(a), true
		}
		return fmt.Sprintf("1.%d.%d", a, b), true
	case a >= 22:
		if c == 0 {
			return fmt.Sprintf("%d.%d", a, b), true
		}
		return fmt.Sprintf("%d.%d.%d", a, b, c), true
	default:
		return "", false
	}
}

// neoforgePrefixes 返回某 MC 版本对应的 NeoForge 版本前缀：
// 1.21.4 → "21.4."；1.21 → "21.0."；26.4.1 → "26.4.1."；1.20.1 → "1.20.1-"（旧工件，实际不可用）。
func neoforgePrefixes(mc string) []string {
	mc = strings.TrimSpace(mc)
	if mc == "1.20.1" {
		return []string{"1.20.1-"}
	}
	if strings.HasPrefix(mc, "1.") {
		rest := strings.TrimPrefix(mc, "1.")
		if !strings.Contains(rest, ".") {
			return []string{rest + ".0."}
		}
		return []string{rest + "."}
	}
	return []string{mc + "."}
}

func hasAnyPrefix(v string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(v, p) {
			return true
		}
	}
	return false
}

func neoforgeVersions(ctx context.Context) ([]Group, error) {
	vers, err := fetchMavenVersions(ctx, neoforgeMetadataURLs()...)
	if err != nil {
		return nil, fmt.Errorf("获取 NeoForge 版本列表失败: %v", err)
	}
	var mcs []string
	for _, v := range vers {
		if !isStableNeoForge(v) {
			continue
		}
		if mc, ok := neoforgeMC(v); ok {
			mcs = append(mcs, mc)
		}
	}
	groups := groupMCVersions(mcs)
	if len(groups) == 0 {
		return nil, fmt.Errorf("NeoForge 版本列表为空")
	}
	return groups, nil
}

// neoforgeSidecarURLs 某版本安装器校验文件的候选地址：BMCLAPI maven 代理优先，官方 maven 回退。
func neoforgeSidecarURLs(version, ext string) []string {
	file := fmt.Sprintf("neoforge-%s-installer.jar.%s", version, ext)
	var urls []string
	if base := strings.TrimRight(neoforgeBMCLBase, "/"); base != "" {
		urls = append(urls, base+"/maven/net/neoforged/neoforge/"+version+"/"+file)
	}
	urls = append(urls, strings.TrimRight(neoforgeMavenBase, "/")+"/"+version+"/"+file)
	return urls
}

func isHexString(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// neoforgeInstallerChecksum 获取指定版本安装器的校验和（sha256 优先，其次 sha1）：
//  1. 先查预置表 neoforgePinnedSHA256（离线可用，覆盖各 MC 版本线的最新稳定版）；
//  2. 未收录时在线拉取 .sha256 / .sha1（BMCLAPI maven 代理 → 官方 maven，单个地址 5 秒超时）；
//  3. 都拿不到返回空串（调用方按无校验下载处理）。
func neoforgeInstallerChecksum(ctx context.Context, version string) (sha256Hex, sha1Hex string) {
	if h := strings.ToLower(neoforgePinnedSHA256[version]); h != "" {
		return h, ""
	}
	for _, probe := range []struct {
		ext  string
		need int
	}{{"sha256", 64}, {"sha1", 40}} {
		for _, u := range neoforgeSidecarURLs(version, probe.ext) {
			tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			txt, err := getText(tctx, u)
			cancel()
			if err != nil {
				continue
			}
			fields := strings.Fields(txt)
			if len(fields) == 0 {
				continue
			}
			h := strings.ToLower(fields[0])
			if len(h) != probe.need || !isHexString(h) {
				continue
			}
			if probe.ext == "sha256" {
				return h, ""
			}
			return "", h
		}
	}
	return "", ""
}

func neoforgeResolve(ctx context.Context, mcVersion, build string) (Download, error) {
	mcVersion = strings.TrimSpace(mcVersion)
	build = strings.TrimSpace(build)
	if mcVersion == "" {
		return Download{}, fmt.Errorf("缺少 Minecraft 版本")
	}
	if mcVersion == "1.20.1" {
		return Download{}, fmt.Errorf("NeoForge 1.20.1 使用旧版 net.neoforged:forge 工件，暂不支持；1.20.1 请改用 Forge")
	}
	vers, err := fetchMavenVersions(ctx, neoforgeMetadataURLs()...)
	if err != nil {
		return Download{}, fmt.Errorf("获取 NeoForge 版本失败: %v", err)
	}

	chosen := ""
	switch strings.ToLower(build) {
	case "", "latest", "recommended":
		// 按「版本号映射回的 MC 版本」精确匹配，而不是按前缀：
		// 26.x 版本号里 MC 版本可能补 0（26.4.0.12 → MC 26.4）或用三段（26.4.1.5 → MC 26.4.1），
		// 前缀匹配会把 26.4.1 的构建错配给 MC 26.4。
		for _, v := range vers {
			if !isStableNeoForge(v) {
				continue
			}
			mc, ok := neoforgeMC(v)
			if !ok || mc != mcVersion {
				continue
			}
			if chosen == "" || compareDot(v, chosen) > 0 {
				chosen = v
			}
		}
		if chosen == "" {
			return Download{}, fmt.Errorf("NeoForge 没有适配 MC %s 的稳定构建", mcVersion)
		}
	default:
		chosen = build
	}
	if !versionTokenRe.MatchString(chosen) || strings.Contains(chosen, "/") {
		return Download{}, fmt.Errorf("非法的 NeoForge 版本号: %q", chosen)
	}

	// 安装器：优先 BMCLAPI 镜像（国内可达），没有配置镜像时走官方 maven
	base := strings.TrimRight(neoforgeBMCLBase, "/")
	u := ""
	if base != "" {
		u = fmt.Sprintf("%s/neoforge/version/%s/download/installer", base, chosen)
	} else {
		u = fmt.Sprintf("%s/%s/neoforge-%s-installer.jar", strings.TrimRight(neoforgeMavenBase, "/"), chosen, chosen)
	}
	// 校验和：预置表 / BMCLAPI 代理与官方 maven 的 .sha256 / .sha1（拿不到也不阻断下载）
	sum256, sum1 := neoforgeInstallerChecksum(ctx, chosen)
	return Download{URL: u, SHA256: sum256, SHA1: sum1, Installer: true}, nil
}
