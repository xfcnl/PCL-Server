package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pcldaemon/internal/mcp"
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
			Description: "查看单个实例的完整配置与状态（可用名称或 ID）。",
			InputSchema: schema(map[string]any{
				"server": prop("实例名称或 ID", "string"),
			}, "server"),
		},
		{
			Name:        "list_server_types",
			Description: "列出支持的服务端类型（Vanilla、Paper、Forge、Fabric 等）及说明。",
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
			Description: "列出检测到的 Java 安装（版本、厂商、路径）。",
			InputSchema: schema(map[string]any{}),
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
			Name:        "create_server",
			Description: "下载并创建新的服务器实例（Vanilla / Paper，耗时数分钟）。自动按设备内存配置 JVM。目标目录必须为空。创建后需用 start_server 启动并同意 EULA。",
			InputSchema: schema(map[string]any{
				"name":      prop("服务器名称（作为子目录名）", "string"),
				"type":      prop("服务端类型：Vanilla 或 Paper", "string"),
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
	default:
		return fmt.Sprintf("服务端类型 %s 尚未在 Go 版接入（目前支持 Vanilla / Paper）。", typ), true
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
	case "Paper":
		builds, err := mcp.PaperBuilds(ctx, mcVersion)
		if err != nil {
			return "查询 Paper 构建失败: " + err.Error(), true
		}
		if len(builds) == 0 {
			return fmt.Sprintf("Paper 不支持 MC %s（没有可用构建）。", mcVersion), true
		}
		chosen := builds[len(builds)-1]
		if build != "" && build != "latest" {
			var want int
			if _, err := fmt.Sscanf(build, "%d", &want); err == nil {
				for _, b := range builds {
					if b.Build == want {
						chosen = b
					}
				}
			}
		}
		if err := mcp.DownloadPaper(ctx, jarPath, mcVersion, chosen); err != nil {
			return err.Error(), true
		}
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
