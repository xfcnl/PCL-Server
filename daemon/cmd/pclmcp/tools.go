package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"pcldaemon/internal/daemon"
	"pcldaemon/internal/javaenv"
	"pcldaemon/internal/mcp"
	stypes "pcldaemon/internal/servertypes"
)

// toolSpec 全部工具的定义（name / description / inputSchema）。
type toolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func prop(desc, typ string) map[string]any {
	return map[string]any{"type": typ, "description": desc}
}

func schema(props map[string]any, required ...string) map[string]any {
	out := map[string]any{
		"type":       "object",
		"properties": props,
	}
	// 空的 required 不写，避免 "required": null 被严格客户端拒绝
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func toolSpecs() []toolSpec {
	return []toolSpec{
		{
			Name:        "list_servers",
			Description: "列出全部 Minecraft 服务器实例：名称、ID、类型、MC 版本、目录与运行状态。",
			InputSchema: schema(map[string]any{}),
		},
		{
			Name:        "get_server_info",
			Description: "查看单个实例的完整配置与状态（可用名称或 ID）；运行中时附带 CPU / 内存占用与在线玩家（在线玩家来自控制台进出消息与 list 结果，可用 send_command 发送 list 刷新）。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
			}, "server"),
		},
		{
			Name:        "list_server_types",
			Description: "列出支持的服务端类型（Vanilla / Paper / Purpur / Fabric 等）及说明。",
			InputSchema: schema(map[string]any{}),
		},
		{
			Name:        "remove_server",
			Description: "从面板删除实例注册记录。安全：保留服务器目录、世界存档与全部文件，仅移除列表条目。运行中的实例不能删除。",
			InputSchema: schema(map[string]any{
				"server":  prop("实例名称或 ID", "string"),
				"confirm": prop("必须显式传 true 确认删除注册记录", "boolean"),
			}, "server"),
		},
		{
			Name:        "list_java",
			Description: "列出检测到的 Java 安装（版本、厂商、路径）。PATH、JAVA_HOME、常见安装目录与托管目录都会扫描。",
			InputSchema: schema(map[string]any{}),
		},
		{
			Name:        "install_java",
			Description: "下载并安装指定主版本的 Adoptium Temurin JRE 到托管目录（Windows / Linux / macOS 按当前系统自动选择），装完后 list_java 可看到，创建 Forge / NeoForge 服务器时会自动使用匹配的版本。",
			InputSchema: schema(map[string]any{
				"major": prop("Java 主版本：8 / 17 / 21 等", "integer"),
			}, "major"),
		},
		{
			Name:        "start_server",
			Description: "启动服务器实例。若尚未同意 Minecraft EULA，会先要求 accept_eula=true。",
			InputSchema: schema(map[string]any{
				"server":     prop("实例名称或 ID", "string"),
				"acceptEula": prop("确认已阅读并同意 https://aka.ms/MinecraftEULA ，允许写入 eula=true", "boolean"),
			}, "server"),
		},
		{
			Name:        "stop_server",
			Description: "优雅停止服务器（发送 stop 指令，超时后强制结束）。",
			InputSchema: schema(map[string]any{
				"server":          prop("实例名称或 ID", "string"),
				"gracefulSeconds": prop("优雅停止等待秒数，默认 30", "integer"),
			}, "server"),
		},
		{
			Name:        "restart_server",
			Description: "重启服务器实例。",
			InputSchema: schema(map[string]any{
				"server":          prop("实例名称或 ID", "string"),
				"gracefulSeconds": prop("优雅停止等待秒数，默认 30", "integer"),
			}, "server"),
		},
		{
			Name:        "send_command",
			Description: "向运行中的服务器控制台发送一条指令（不带前导 /，例如 \"list\"、\"say 你好\"、\"op 玩家名\"）。",
			InputSchema: schema(map[string]any{
				"server":  prop("实例名称或 ID", "string"),
				"command": prop("控制台指令，单行", "string"),
			}, "server", "command"),
		},
		{
			Name:        "read_console",
			Description: "读取服务器控制台最近日志（默认 50 行，最多 500 行）。只有本 MCP 进程启动的实例才有日志。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
				"lines":  prop("读取行数，默认 50", "integer"),
			}, "server"),
		},
		{
			Name:        "update_server_settings",
			Description: "修改实例的内存、JVM 参数、Java 路径或显示名称。仅更新注册配置，重启服务器后生效。",
			InputSchema: schema(map[string]any{
				"server":    prop("实例名称或 ID", "string"),
				"maxMemory": prop("最大内存 MiB，0 表示不修改", "integer"),
				"minMemory": prop("最小内存 MiB，0 表示不修改", "integer"),
				"jvmArgs":   prop("额外 JVM 参数，空字符串表示不修改", "string"),
				"javaPath":  prop("Java 可执行路径或 auto，空字符串表示不修改", "string"),
				"newName":   prop("新的显示名称，空字符串表示不修改", "string"),
			}, "server"),
		},
		{
			Name:        "read_server_properties",
			Description: "读取服务器目录下的 server.properties 全文。文件可能需首次启动后才会生成。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
			}, "server"),
		},
		{
			Name:        "set_server_property",
			Description: "修改 server.properties 中的单个键值（如 server-port、online-mode、motd、max-players、view-distance、difficulty、pvp）。停服状态下修改，重启后生效。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
				"key":    prop("属性键，如 server-port / online-mode / motd", "string"),
				"value":  prop("属性值", "string"),
			}, "server", "key", "value"),
		},
		{
			Name:        "list_server_files",
			Description: "列出服务器目录内容（世界、插件、模组、日志、配置等），用于了解实例现状。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
			}, "server"),
		},
		{
			Name:        "list_mc_versions",
			Description: "查询某服务端类型支持的 Minecraft 版本（在线，失败时回退本地列表）。",
			InputSchema: schema(map[string]any{
				"type": prop("服务端类型，如 Paper / Vanilla", "string"),
			}, "type"),
		},
		{
			Name:        "list_builds",
			Description: "查询指定 MC 版本下某服务端类型的可用构建，判断该组合是否受支持。",
			InputSchema: schema(map[string]any{
				"type":      prop("服务端类型，如 Paper", "string"),
				"mcVersion": prop("Minecraft 版本，如 1.20.4", "string"),
			}, "type", "mcVersion"),
		},
		{
			Name:        "backup_server",
			Description: "立即备份实例目录为 zip（保存在实例目录 backups/ 下，保留最新 10 份）。运行中的实例会先发送 save-off + save-all flush，确保世界文件完整。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
				"name":   prop("备份标签，默认 manual", "string"),
			}, "server"),
		},
		{
			Name:        "list_backups",
			Description: "列出实例的备份文件（新→旧，含大小与时间）。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
			}, "server"),
		},
		{
			Name:        "restore_backup",
			Description: "从备份还原实例目录（覆盖世界文件）。要求实例已停止；还原前会自动先做一次保护性备份。需显式传 confirm=true。",
			InputSchema: schema(map[string]any{
				"server":  prop("实例名称或 ID", "string"),
				"file":    prop("备份文件名（来自 list_backups）", "string"),
				"confirm": prop("必须显式传 true 确认覆盖还原", "boolean"),
			}, "server", "file"),
		},
		{
			Name:        "list_mods",
			Description: "列出实例已安装的模组 / 插件及启用状态、大小与来源（Fabric / Forge / NeoForge 查 mods/，Paper / Purpur / Folia 查 plugins/）。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
			}, "server"),
		},
		{
			Name:        "search_mods",
			Description: "在 Modrinth 上搜索模组或插件。带 server 时按实例类型自动选择搜索模组（Fabric / Forge / NeoForge）或插件（Paper / Purpur / Folia），并默认按实例的 MC 版本过滤；不带 server 时用 type 指定 mod 或 plugin。",
			InputSchema: schema(map[string]any{
				"query":  prop("搜索关键词，如 sodium、EssentialsX", "string"),
				"server": prop("实例名称或 ID（可选；给出时自动决定模组/插件与 MC 版本）", "string"),
				"mc":     prop("Minecraft 版本过滤，多个用空格分隔；留空用实例版本", "string"),
				"type":   prop("mod 或 plugin（仅不带 server 时生效，默认 mod）", "string"),
				"limit":  prop("返回条数，默认 10，最多 20", "integer"),
			}, "query"),
		},
		{
			Name:        "list_mod_versions",
			Description: "列出某个模组 / 插件对指定实例可用的版本（按实例的 MC 版本与加载器过滤，只含服务端可用版本），返回 versionId 供 install_mod 使用。",
			InputSchema: schema(map[string]any{
				"server":    prop("实例名称或 ID", "string"),
				"projectId": prop("模组 / 插件 ID（来自 search_mods）", "string"),
			}, "server", "projectId"),
		},
		{
			Name:        "install_mod",
			Description: "下载并安装指定版本的模组 / 插件到实例对应目录（mods/ 或 plugins/），自动校验 SHA1；同一模组的旧版本会在安装成功后自动移除。服务器运行中也可安装，重启后生效。",
			InputSchema: schema(map[string]any{
				"server":    prop("实例名称或 ID", "string"),
				"projectId": prop("模组 / 插件 ID（来自 search_mods）", "string"),
				"versionId": prop("版本 ID（来自 list_mod_versions）", "string"),
			}, "server", "projectId", "versionId"),
		},
		{
			Name:        "toggle_mod",
			Description: "启用 / 禁用一个已装的模组或插件（在 mods/ 与 mods_disabled/ 或 plugins/ 与 plugins_disabled/ 之间移动）。服务器运行中不可操作。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
				"file":   prop("文件名（来自 list_mods）", "string"),
			}, "server", "file"),
		},
		{
			Name:        "remove_mod",
			Description: "删除一个已装的模组或插件文件（启用或禁用目录都查）。服务器运行中不可操作，需显式传 confirm=true。",
			InputSchema: schema(map[string]any{
				"server":  prop("实例名称或 ID", "string"),
				"file":    prop("文件名（来自 list_mods）", "string"),
				"confirm": prop("必须显式传 true 确认删除文件", "boolean"),
			}, "server", "file"),
		},
		{
			Name:        "create_server",
			Description: "下载并创建新的服务器实例（Vanilla / Paper / Purpur / Fabric / Forge / NeoForge，耗时数分钟；Forge / NeoForge 会运行官方安装器，需要本机有匹配的 Java，可先用 install_java 安装）。自动按设备内存配置 JVM。目标目录必须为空。创建后需用 start_server 启动并同意 EULA。",
			InputSchema: schema(map[string]any{
				"name":      prop("服务器名称（作为子目录名）", "string"),
				"type":      prop("服务端类型：Vanilla / Paper / Purpur / Fabric / Forge / NeoForge", "string"),
				"mcVersion": prop("Minecraft 版本，如 1.21.1", "string"),
				"directory": prop("安装根目录，服务器将创建在 <directory>/<name>；留空使用默认实例目录", "string"),
				"build":     prop("构建号，默认 latest（仅 Paper 有效）", "string"),
				"javaPath":  prop("Java 可执行路径，默认 auto 使用 PATH", "string"),
			}, "name", "type", "mcVersion"),
		},
	}
}

// createServer 下载服务端并注册新实例。
func (s *server) createServer(ctx context.Context, args map[string]any) (string, bool) {
	name := strings.TrimSpace(argStr(args, "name"))
	typ := argStr(args, "type")
	mcVersion := strings.TrimSpace(argStr(args, "mcVersion"))
	baseDir := argStr(args, "directory")
	build := argStr(args, "build")
	javaPath := argStr(args, "javaPath")

	if name == "" || mcVersion == "" {
		return "缺少必填参数：name / type / mcVersion。", true
	}
	if strings.ContainsAny(name, `\/:*?"<>|`) || name == "." || name == ".." {
		return "名称含非法字符。", true
	}
	typCanonical := ""
	switch strings.ToLower(typ) {
	case "vanilla":
		typCanonical = "Vanilla"
	case "paper":
		typCanonical = "Paper"
	case "purpur":
		typCanonical = "Purpur"
	case "fabric":
		typCanonical = "Fabric"
	case "forge":
		typCanonical = "Forge"
	case "neoforge":
		typCanonical = "NeoForge"
	default:
		return fmt.Sprintf("服务端类型 %s 尚未在 Go 版接入（目前支持 Vanilla / Paper / Purpur / Fabric / Forge / NeoForge）。", typ), true
	}

	// 默认实例目录与 .NET 版一致
	if baseDir == "" {
		baseDir = filepath.Join(os.Getenv("LOCALAPPDATA"), "PCL.Server", "servers")
	}
	instDir := filepath.Join(baseDir, name)
	if entries, err := os.ReadDir(instDir); err == nil && len(entries) > 0 {
		return fmt.Sprintf("目标目录 %s 非空，为避免覆盖存档已中止。", instDir), true
	}
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		return "创建目录失败: " + err.Error(), true
	}
	jarPath := filepath.Join(instDir, "server.jar")
	launchArgs := ""

	switch typCanonical {
	case "Vanilla":
		url, sha1, err := mcp.VanillaDownloadInfo(ctx, mcVersion)
		if err != nil {
			return "解析下载地址失败: " + err.Error(), true
		}
		// Vanilla 的完整性校验用 Mojang 清单的 SHA1
		if err := mcp.DownloadVanillaJar(ctx, jarPath, url, sha1); err != nil {
			return err.Error(), true
		}
	case "Paper", "Purpur", "Fabric":
		dl, err := stypes.Resolve(ctx, typCanonical, mcVersion, buildOrDefault(build))
		if err != nil {
			return "解析下载地址失败: " + err.Error(), true
		}
		if err := mcp.DownloadTyped(ctx, jarPath, dl); err != nil {
			return err.Error(), true
		}
	case "Forge", "NeoForge":
		// 下载的是安装器：需要匹配的 Java 运行 --installServer，生成 libraries/ 与启动参数文件
		dl, err := stypes.Resolve(ctx, typCanonical, mcVersion, buildOrDefault(build))
		if err != nil {
			return "解析安装器地址失败: " + err.Error(), true
		}
		java := javaenv.PickFor(mcVersion, javaenv.Detect(ctx, false))
		if java == nil {
			req := javaenv.RequiredMajor(mcVersion)
			if req > 0 {
				return fmt.Sprintf("%s %s 的安装器需要 Java %d，但本机没有检测到匹配的 Java。可先调用 install_java（major=%d），再重试 create_server。", typCanonical, mcVersion, req, req), true
			}
			return "本机未检测到可用的 Java。可先调用 install_java 安装，再重试 create_server。", true
		}
		installer := filepath.Join(instDir, ".pcl-installer.jar")
		if err := mcp.DownloadTyped(ctx, installer, dl); err != nil {
			_ = os.Remove(installer)
			return "下载安装器失败: " + err.Error(), true
		}
		log.Printf("[create_server] 使用 %s %s 运行 %s 安装器（%s %s）", java.Vendor, java.Version, typCanonical, mcVersion, buildOrDefault(build))
		err = daemon.RunServerInstaller(ctx, java.Path, installer, instDir, func(line string) {
			log.Printf("[安装器] %s", line)
		})
		_ = os.Remove(installer)
		if err != nil {
			return fmt.Sprintf("%s 安装器执行失败: %v", typCanonical, err), true
		}
		launchArgs = daemon.FindLaunchArgs(instDir)
		if launchArgs == "" {
			return fmt.Sprintf("安装器已结束，但没有找到启动参数文件（libraries/.../%s）。较老的 %s 版本（≤1.16.5）不使用该流程，暂不支持。", daemon.LaunchArgsFileName(), typCanonical), true
		}
		log.Printf("[create_server] 已生成启动参数文件: %s", launchArgs)
	}

	// 自动按设备内存配置 JVM（物理内存的 1/4，夹在 [1024, 16384]）
	total := mcp.TotalMemoryMB()
	maxMem := int(total / 4)
	if maxMem < 1024 {
		maxMem = 1024
	}
	if maxMem > 16384 {
		maxMem = 16384
	}

	row := map[string]any{}
	mcp.SetStr(row, "Name", name)
	mcp.SetStr(row, "Type", typCanonical)
	mcp.SetStr(row, "McVersion", mcVersion)
	mcp.SetStr(row, "Build", buildOrDefault(build))
	mcp.SetInt(row, "MaxMemory", maxMem)
	mcp.SetInt(row, "MinMemory", 512)
	mcp.SetStr(row, "JvmArgs", "-XX:+UseG1GC")
	mcp.SetStr(row, "JavaPath", orDefault(javaPath, "auto"))
	mcp.SetStr(row, "Directory", instDir)
	if launchArgs != "" {
		mcp.SetStr(row, "LaunchArgs", launchArgs)
	}
	// 与 .NET 版结构对齐的默认子对象
	row["Properties"] = defaultProperties()
	row["Network"] = map[string]any{"Port": float64(25565), "QueryPort": float64(25565), "RconPort": float64(25575), "BindAddress": "0.0.0.0"}
	row["Backup"] = map[string]any{"Enabled": false, "CronExpression": "0 3 * * *", "RetentionDays": float64(7), "Paths": nil}
	row["Mods"] = map[string]any{"Plugins": nil, "Mods": nil}
	ensureIDInRow(row)

	rows, err := s.store.List()
	if err != nil {
		return "读取注册表失败: " + err.Error(), true
	}
	rows = append(rows, row)
	if err := s.store.Save(rows); err != nil {
		return "保存注册表失败: " + err.Error(), true
	}
	return fmt.Sprintf("已创建并下载完成「%s」（%s %s）。\n目录: %s\n内存: 512–%d MiB\nJVM: -XX:+UseG1GC\n用 start_server 启动（需 acceptEula=true 同意 EULA）。",
		name, typCanonical, mcVersion, instDir, maxMem), false
}

func buildOrDefault(b string) string {
	if b == "" {
		return "latest"
	}
	return b
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// defaultProperties 与 .NET ServerInstanceConfig 的默认值对齐。
func defaultProperties() map[string]any {
	return map[string]any{
		"ServerIp": "", "ServerPort": float64(25565), "Motd": "A Minecraft Server",
		"MaxPlayers": float64(20), "OnlineMode": true, "AllowFlight": false,
		"LevelName": "world", "Gamemode": "survival", "Difficulty": "normal",
		"Hardcore": false, "Pvp": true, "SpawnAnimals": true, "SpawnMonsters": true,
		"SpawnNpcs": true, "ViewDistance": float64(10), "SimulationDistance": float64(10),
		"EnableCommandBlock": false, "EnableRcon": false, "RconPassword": "",
		"RconPort": float64(25575), "ForceGamemode": false, "EnableQuery": false,
		"QueryPort": float64(25565), "Extra": nil,
	}
}

// ensureIDInRow 按目录生成稳定 ID（与 .NET 逻辑一致）。
func ensureIDInRow(row map[string]any) {
	if mcp.GetStr(row, "Id") != "" {
		return
	}
	dir := mcp.GetStr(row, "Directory")
	key := filepath.Clean(dir)
	if filepath.Separator == '\\' {
		key = strings.ToUpper(key)
	}
	sum := sha256.Sum256([]byte(key))
	row["Id"] = hex.EncodeToString(sum[:])[:32]
}
