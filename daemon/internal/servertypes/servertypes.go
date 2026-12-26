// Package servertypes 服务端类型元数据与下载解析（daemon 与 MCP 共用）。
// 支持类型：Vanilla（piston-meta + BMCLAPI 镜像）、Paper（Fill API v3）、
// Purpur（purpurmc.org v2）、Fabric（meta.fabricmc.net v2）、
// Forge（maven 元数据 + promotions）、NeoForge（maven 元数据经 BMCLAPI 代理）。
// Forge / NeoForge 没有可直接下载的 server.jar：Resolve 返回 Installer=true 的安装器地址，
// 由调用方运行安装器（--installServer）后再启动。
package servertypes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Info 服务端类型元数据。
type Info struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Supported   bool   `json:"supported"`
}

// All 全部类型及支持状态（顺序即 UI 展示顺序）。
var All = []Info{
	{"Vanilla", "原版服务端（官方 server.jar）", true},
	{"Paper", "高性能插件服务端（PaperMC）", true},
	{"Purpur", "Paper 下游，更多可配置项", true},
	{"Fabric", "轻量级模组加载器", true},
	{"Forge", "经典模组加载器（安装器安装）", true},
	{"NeoForge", "Forge 社区分支（安装器安装）", true},
	{"Folia", "Paper 多线程分区分服分支（规划中）", false},
	{"Mohist", "插件+模组混合端（规划中）", false},
	{"Spigot", "经典插件平台（规划中）", false},
	{"Sponge", "插件平台（规划中）", false},
}

// Supported 判断类型是否已支持（不区分大小写）。
func Supported(name string) bool {
	for _, t := range All {
		if strings.EqualFold(t.Name, name) {
			return t.Supported
		}
	}
	return false
}

// Item 版本列表条目。
type Item struct {
	Version string `json:"version"`
	Badge   string `json:"badge,omitempty"`
}

// Group 分组后的版本列表。
type Group struct {
	Title string `json:"title"`
	Items []Item `json:"items"`
}

// Download 解析出的下载任务。
type Download struct {
	URL       string
	SHA256    string // 有则按 SHA256 校验
	SHA1      string // 有则按 SHA1 校验
	Installer bool   // true 表示这是安装器（Forge / NeoForge），需要安装流程而非直接当 server.jar
}

// ListVersions 拉取指定类型的版本分组（在线）。
func ListVersions(ctx context.Context, stype string) ([]Group, error) {
	switch strings.ToLower(stype) {
	case "paper":
		return paperVersions(ctx)
	case "purpur":
		return purpurVersions(ctx)
	case "fabric":
		return fabricVersions(ctx)
	case "forge":
		return forgeVersions(ctx)
	case "neoforge":
		return neoforgeVersions(ctx)
	default:
		return nil, fmt.Errorf("类型 %s 的版本列表暂由其他通道提供", stype)
	}
}

// Resolve 解析指定类型版本的 server.jar 下载地址与校验和。
func Resolve(ctx context.Context, stype, mcVersion, build string) (Download, error) {
	switch strings.ToLower(stype) {
	case "paper":
		return paperResolve(ctx, mcVersion, build)
	case "purpur":
		return purpurResolve(ctx, mcVersion, build)
	case "fabric":
		return fabricResolve(ctx, mcVersion)
	case "forge":
		return forgeResolve(ctx, mcVersion, build)
	case "neoforge":
		return neoforgeResolve(ctx, mcVersion, build)
	default:
		return Download{}, fmt.Errorf("类型 %s 暂不支持", stype)
	}
}

// ---------- 公共 HTTP ----------

var client = &http.Client{Timeout: 20 * time.Second}

func getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pcldaemon/0.3")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, url)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// famKey 提取版本号前三段数字（家族排序用）。
func famKey(v string) [3]int {
	var key [3]int
	parts := strings.SplitN(v, ".", 3)
	for i := 0; i < len(parts) && i < 3; i++ {
		n := 0
		for _, c := range parts[i] {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
		}
		key[i] = n
	}
	return key
}

// ---------- Paper（Fill API v3） ----------

const paperBase = "https://fill.papermc.io/v3/projects/paper"

func paperVersions(ctx context.Context) ([]Group, error) {
	var out struct {
		Versions map[string][]string `json:"versions"`
	}
	if err := getJSON(ctx, paperBase, &out); err != nil {
		return nil, err
	}
	families := make([]string, 0, len(out.Versions))
	for fam := range out.Versions {
		families = append(families, fam)
	}
	sort.Slice(families, func(i, j int) bool {
		a, b := famKey(families[i]), famKey(families[j])
		for k := 0; k < 3; k++ {
			if a[k] != b[k] {
				return a[k] > b[k]
			}
		}
		return families[i] > families[j]
	})
	var groups []Group
	for _, fam := range families {
		items := make([]Item, 0, len(out.Versions[fam]))
		for i, v := range out.Versions[fam] {
			it := Item{Version: v}
			if i == 0 && len(groups) == 0 {
				it.Badge = "最新"
			}
			items = append(items, it)
		}
		groups = append(groups, Group{Title: fam, Items: items})
	}
	return groups, nil
}

type paperBuild struct {
	ID        int `json:"id"`
	Downloads struct {
		ServerDefault struct {
			URL       string `json:"url"`
			Checksums struct {
				SHA256 string `json:"sha256"`
			} `json:"checksums"`
		} `json:"server:default"`
	} `json:"downloads"`
}

func paperResolveBuilds(ctx context.Context, mcVersion string) ([]paperBuild, error) {
	var builds []paperBuild
	if err := getJSON(ctx, fmt.Sprintf("%s/versions/%s/builds", paperBase, mcVersion), &builds); err != nil {
		return nil, err
	}
	return builds, nil
}

func paperResolve(ctx context.Context, mcVersion, build string) (Download, error) {
	if build == "" || build == "latest" {
		var b paperBuild
		if err := getJSON(ctx, fmt.Sprintf("%s/versions/%s/builds/latest", paperBase, mcVersion), &b); err != nil {
			return Download{}, err
		}
		if b.ID == 0 {
			return Download{}, fmt.Errorf("Paper 不支持 MC %s 或没有可用构建", mcVersion)
		}
		return Download{URL: b.Downloads.ServerDefault.URL, SHA256: b.Downloads.ServerDefault.Checksums.SHA256}, nil
	}
	var builds []paperBuild
	if err := getJSON(ctx, fmt.Sprintf("%s/versions/%s/builds", paperBase, mcVersion), &builds); err != nil {
		return Download{}, err
	}
	for _, b := range builds {
		if fmt.Sprint(b.ID) == build {
			return Download{URL: b.Downloads.ServerDefault.URL, SHA256: b.Downloads.ServerDefault.Checksums.SHA256}, nil
		}
	}
	return Download{}, fmt.Errorf("Paper MC %s 没有构建 %s", mcVersion, build)
}

// ---------- Purpur（purpurmc.org v2） ----------

const purpurBase = "https://api.purpurmc.org/v2/purpur"

func purpurVersions(ctx context.Context) ([]Group, error) {
	var out struct {
		Versions []string `json:"versions"`
	}
	if err := getJSON(ctx, purpurBase, &out); err != nil {
		return nil, err
	}
	// 官方升序返回，倒序展示（新→旧）
	items := make([]Item, 0, len(out.Versions))
	for i := len(out.Versions) - 1; i >= 0; i-- {
		it := Item{Version: out.Versions[i]}
		if i == len(out.Versions)-1 {
			it.Badge = "最新"
		}
		items = append(items, it)
	}
	return []Group{{Title: "全部版本", Items: items}}, nil
}

func purpurResolve(ctx context.Context, mcVersion, build string) (Download, error) {
	var v struct {
		Builds struct {
			Latest string `json:"latest"`
		} `json:"builds"`
	}
	if err := getJSON(ctx, fmt.Sprintf("%s/%s", purpurBase, mcVersion), &v); err != nil {
		return Download{}, err
	}
	if v.Builds.Latest == "" {
		return Download{}, fmt.Errorf("Purpur 不支持 MC %s 或没有可用构建", mcVersion)
	}
	if build == "" || build == "latest" {
		build = v.Builds.Latest
	}
	return Download{URL: fmt.Sprintf("%s/%s/%s/download", purpurBase, mcVersion, build)}, nil
}

// ---------- Fabric（meta.fabricmc.net v2） ----------

const fabricBase = "https://meta.fabricmc.net/v2"

func fabricVersions(ctx context.Context) ([]Group, error) {
	var out []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := getJSON(ctx, fabricBase+"/versions/game", &out); err != nil {
		return nil, err
	}
	var stable, all []Item
	for i, g := range out {
		if g.Stable {
			it := Item{Version: g.Version}
			if len(stable) == 0 {
				it.Badge = "最新"
			}
			stable = append(stable, it)
		}
		if i >= 60 {
			break
		}
	}
	// 全量里补充最新的几个非 stable（快照预览）
	seen := map[string]bool{}
	for _, it := range stable {
		seen[it.Version] = true
	}
	count := 0
	for _, g := range out {
		if !g.Stable && !seen[g.Version] && count < 10 {
			all = append(all, Item{Version: g.Version})
			count++
		}
	}
	groups := []Group{{Title: "正式版", Items: stable}}
	if len(all) > 0 {
		groups = append(groups, Group{Title: "预览版", Items: all})
	}
	return groups, nil
}

func fabricResolve(ctx context.Context, mcVersion string) (Download, error) {
	// 最新稳定 loader
	var loaders []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := getJSON(ctx, fmt.Sprintf("%s/versions/loader/%s", fabricBase, mcVersion), &loaders); err != nil {
		return Download{}, err
	}
	if len(loaders) == 0 {
		return Download{}, fmt.Errorf("Fabric 不支持 MC %s", mcVersion)
	}
	loader := loaders[0].Loader.Version
	for _, l := range loaders {
		if l.Loader.Stable {
			loader = l.Loader.Version
			break
		}
	}
	// 最新稳定 installer
	var installers []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := getJSON(ctx, fabricBase+"/versions/installer", &installers); err != nil {
		return Download{}, err
	}
	installer := installers[0].Version
	for _, i := range installers {
		if i.Stable {
			installer = i.Version
			break
		}
	}
	// 官方 meta 直接生成可启动的 server launcher jar
	url := fmt.Sprintf("%s/versions/loader/%s/%s/%s/server/jar", fabricBase, mcVersion, loader, installer)
	return Download{URL: url}, nil
}

// PaperBuild Paper 的一个构建（MCP list_builds 用）。
type PaperBuild = paperBuild

// PaperBuilds 列出某 MC 版本的全部 Paper 构建（降序，最新在前）。
func PaperBuilds(ctx context.Context, mcVersion string) ([]PaperBuild, error) {
	return paperResolveBuilds(ctx, mcVersion)
}

// GetJSON 导出的 JSON GET（MCP list_builds 查 Purpur 构建用）。
func GetJSON(ctx context.Context, url string, v any) error { return getJSON(ctx, url, v) }
