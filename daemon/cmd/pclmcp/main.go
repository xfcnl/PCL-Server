// pclmcp —— PCL Server 的 Go 版 MCP 服务器（stdio JSON-RPC）。
// 与 .NET 版工具面一致，共用 %LOCALAPPDATA%\PCL.Server\desktop-servers.json 注册表。
// 用法（MCP 客户端配置）：command = <路径>/pclmcp.exe
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pcldaemon/internal/backup"
	"pcldaemon/internal/mcp"
	stypes "pcldaemon/internal/servertypes"
)

const protocolVersion = "2024-11-05"

func main() {
	// stdio 传输占用 stdout，日志一律走 stderr。
	log.SetOutput(os.Stderr)

	store := mcp.NewStore()
	rt := mcp.NewRuntime()
	srv := &server{store: store, rt: rt}

	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<24)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			log.Printf("忽略无法解析的消息: %v", err)
			continue
		}
		if msg.Method == "" || strings.HasPrefix(msg.Method, "notifications/") {
			continue // 通知无响应
		}
		if err := srv.dispatch(out, msg.ID, msg.Method, msg.Params); err != nil {
			log.Printf("处理 %s 失败: %v", msg.Method, err)
		}
		out.Flush()
	}
}

type server struct {
	store *mcp.Store
	rt    *mcp.Runtime
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *server) dispatch(out *bufio.Writer, id json.RawMessage, method string, params json.RawMessage) error {
	var result any
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &p)
		ver := p.ProtocolVersion
		if ver == "" {
			ver = protocolVersion
		}
		result = map[string]any{
			"protocolVersion": ver,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "pclmcp", "version": "0.2.0"},
		}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": toolSpecs()}
	case "tools/call":
		r, err := s.callTool(params)
		if err != nil {
			return writeRPC(out, id, nil, &rpcError{Code: -32000, Message: err.Error()})
		}
		result = r
	default:
		return writeRPC(out, id, nil, &rpcError{Code: -32601, Message: "method not found: " + method})
	}
	return writeRPC(out, id, result, nil)
}

func writeRPC(out *bufio.Writer, id json.RawMessage, result any, rpcErr *rpcError) error {
	resp := map[string]any{"jsonrpc": "2.0", "id": id}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = out.Write(append(b, '\n'))
	return err
}

// ---------- tools/call ----------

func (s *server) callTool(params json.RawMessage) (any, error) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, err
	}
	var args map[string]any
	_ = json.Unmarshal(p.Arguments, &args)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	text, isErr := s.route(ctx, p.Name, args)
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isErr,
	}, nil
}

func (s *server) route(ctx context.Context, name string, args map[string]any) (text string, isErr bool) {
	switch name {
	case "list_servers":
		return s.listServers(), false
	case "get_server_info":
		return s.getServerInfo(argStr(args, "server")), false
	case "list_server_types":
		return s.listServerTypes(), false
	case "remove_server":
		return s.removeServer(argStr(args, "server"), argBool(args, "confirm")), false
	case "list_java":
		return s.listJava(ctx), false
	case "start_server":
		return s.startServer(argStr(args, "server"), argBool(args, "acceptEula"))
	case "stop_server":
		return s.stopServer(argStr(args, "server"), argInt(args, "gracefulSeconds", 30))
	case "restart_server":
		return s.restartServer(argStr(args, "server"), argInt(args, "gracefulSeconds", 30))
	case "send_command":
		return s.sendCommand(argStr(args, "server"), argStr(args, "command"))
	case "read_console":
		return s.readConsole(argStr(args, "server"), argInt(args, "lines", 50)), false
	case "update_server_settings":
		return s.updateSettings(args)
	case "read_server_properties":
		return s.readProperties(argStr(args, "server")), false
	case "set_server_property":
		return s.setProperty(argStr(args, "server"), argStr(args, "key"), argStr(args, "value"))
	case "list_server_files":
		return s.listFiles(argStr(args, "server")), false
	case "backup_server":
		return s.backupServer(ctx, argStr(args, "server"), argStr(args, "name"))
	case "list_backups":
		return s.listBackups(argStr(args, "server")), false
	case "restore_backup":
		return s.restoreBackup(ctx, argStr(args, "server"), argStr(args, "file"), argBool(args, "confirm"))
	case "list_mc_versions":
		return s.listMcVersions(ctx, argStr(args, "type")), false
	case "list_builds":
		return s.listBuilds(ctx, argStr(args, "type"), argStr(args, "mcVersion")), false
	case "install_java":
		return s.installJava(ctx, argInt(args, "major", 0))
	case "list_mods":
		return s.listMods(argStr(args, "server"))
	case "search_mods":
		return s.searchMods(ctx, args)
	case "list_mod_versions":
		return s.listModVersions(ctx, argStr(args, "server"), argStr(args, "projectId"))
	case "install_mod":
		return s.installMod(ctx, args)
	case "toggle_mod":
		return s.toggleMod(argStr(args, "server"), argStr(args, "file"))
	case "remove_mod":
		return s.removeMod(argStr(args, "server"), argStr(args, "file"), argBool(args, "confirm"))
	case "create_server":
		return s.createServer(ctx, args)
	default:
		return "未知工具：" + name, true
	}
}

// ---------- 参数辅助 ----------

func argStr(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

func argInt(args map[string]any, key string, def int) int {
	if v, ok := args[key].(float64); ok {
		return int(v)
	}
	return def
}

func argBool(args map[string]any, key string) bool {
	v, _ := args[key].(bool)
	return v
}

// ---------- 工具实现 ----------

func (s *server) listServers() string {
	rows, err := s.store.List()
	if err != nil {
		return "读取实例注册表失败: " + err.Error()
	}
	if len(rows) == 0 {
		return "当前没有服务器实例。可用 create_server 创建。"
	}
	mcp.SortRows(rows)
	var sb strings.Builder
	for _, row := range rows {
		id := mcp.GetStr(row, "Id")
		status := "已停止"
		if s.rt.IsRunning(id) {
			status = "运行中"
		}
		fmt.Fprintf(&sb, "- %s | %s %s | ID=%s | %s | %s\n",
			mcp.GetStr(row, "Name"), mcp.GetStr(row, "Type"), mcp.GetStr(row, "McVersion"),
			id, status, mcp.GetStr(row, "Directory"))
	}
	return sb.String()
}

func (s *server) findOrErr(server string) (map[string]any, string) {
	if server == "" {
		return nil, "缺少参数 server（实例名称或 ID）。"
	}
	row, err := s.store.Find(server)
	if err != nil {
		return nil, "读取实例注册表失败: " + err.Error()
	}
	if row == nil {
		return nil, fmt.Sprintf("找不到实例「%s」。先用 list_servers 查看。", server)
	}
	return row, ""
}

func (s *server) getServerInfo(server string) string {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr
	}
	return mcp.Describe(s.rt, row)
}

func (s *server) listServerTypes() string {
	var sb strings.Builder
	for _, t := range mcp.ServerTypes {
		state := "已支持"
		if !t.Supported {
			state = "规划中"
		}
		fmt.Fprintf(&sb, "- %s: %s（%s）\n", t.Name, t.Description, state)
	}
	return sb.String()
}

func (s *server) removeServer(server string, confirm bool) string {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr
	}
	if !confirm {
		return fmt.Sprintf("未确认。此操作只删除「%s」的注册记录，目录 %s 与世界存档保留。确认请传 confirm=true。",
			mcp.GetStr(row, "Name"), mcp.GetStr(row, "Directory"))
	}
	if s.rt.IsRunning(mcp.GetStr(row, "Id")) {
		return "实例正在运行，请先 stop_server。"
	}
	if err := s.store.Remove(mcp.GetStr(row, "Id")); err != nil {
		return "删除失败: " + err.Error()
	}
	return fmt.Sprintf("已删除注册记录：%s。目录未改动：%s", mcp.GetStr(row, "Name"), mcp.GetStr(row, "Directory"))
}

func (s *server) listJava(ctx context.Context) string {
	lines := mcp.DetectJava(ctx)
	if len(lines) == 0 {
		return "未检测到 Java。实例可使用 JavaPath=auto 依赖 PATH。"
	}
	return strings.Join(lines, "\n")
}

func (s *server) startServer(server string, acceptEula bool) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	id := mcp.GetStr(row, "Id")
	if s.rt.IsRunning(id) {
		return fmt.Sprintf("「%s」已在运行 (PID %d)。", mcp.GetStr(row, "Name"), s.rt.Pid(id)), true
	}
	switch mcp.EulaState(row) {
	case "absent", "false":
		if !acceptEula {
			return fmt.Sprintf("「%s」尚未同意 Minecraft EULA。请确认用户已阅读 https://aka.ms/MinecraftEULA 后，以 accept_eula=true 重新调用。",
				mcp.GetStr(row, "Name")), true
		}
		if err := mcp.WriteEula(row); err != nil {
			return "写入 eula.txt 失败: " + err.Error(), true
		}
	}
	if err := s.rt.Start(row); err != nil {
		return "启动失败：" + err.Error(), true
	}
	return fmt.Sprintf("已启动「%s」，PID=%d。用 read_console 查看启动日志，用 send_command 发送指令。",
		mcp.GetStr(row, "Name"), s.rt.Pid(id)), false
}

func (s *server) stopServer(server string, gracefulSeconds int) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	sec := gracefulSeconds
	if sec < 5 {
		sec = 5
	}
	if sec > 300 {
		sec = 300
	}
	if err := s.rt.Stop(mcp.GetStr(row, "Id"), time.Duration(sec)*time.Second); err != nil {
		return err.Error(), true
	}
	return fmt.Sprintf("已停止「%s」。", mcp.GetStr(row, "Name")), false
}

func (s *server) restartServer(server string, gracefulSeconds int) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	if s.rt.IsRunning(mcp.GetStr(row, "Id")) {
		if text, isErr := s.stopServer(server, gracefulSeconds); isErr {
			return text, true
		}
	}
	return s.startServer(mcp.GetStr(row, "Name"), true)
}

func (s *server) sendCommand(server, command string) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	if err := s.rt.SendCommand(mcp.GetStr(row, "Id"), command); err != nil {
		return err.Error(), true
	}
	return fmt.Sprintf("已发送：%s\n稍后用 read_console 查看输出。", command), false
}

func (s *server) readConsole(server string, lines int) string {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr
	}
	if lines < 1 {
		lines = 1
	}
	if lines > 500 {
		lines = 500
	}
	return s.rt.ReadLog(mcp.GetStr(row, "Id"), lines)
}

func (s *server) updateSettings(args map[string]any) (string, bool) {
	row, errStr := s.findOrErr(argStr(args, "server"))
	if errStr != "" {
		return errStr, true
	}
	maxMem := argInt(args, "maxMemory", 0)
	minMem := argInt(args, "minMemory", 0)
	max := maxMem
	if max <= 0 {
		max = mcp.GetInt(row, "MaxMemory", 2048)
	}
	min := minMem
	if min <= 0 {
		min = mcp.GetInt(row, "MinMemory", 512)
	}
	if min < 256 || max < min || max > 65536 {
		return fmt.Sprintf("内存参数无效：min=%d, max=%d（要求 256 ≤ min ≤ max ≤ 65536）。", min, max), true
	}
	if v := argStr(args, "newName"); v != "" {
		if strings.ContainsAny(v, `\/:*?"<>|`) || v == "." || v == ".." {
			return "新名称含非法字符。", true
		}
		mcp.SetStr(row, "Name", strings.TrimSpace(v))
	}
	if v := argStr(args, "jvmArgs"); v != "" {
		mcp.SetStr(row, "JvmArgs", v)
	}
	if v := argStr(args, "javaPath"); v != "" {
		mcp.SetStr(row, "JavaPath", v)
	}
	mcp.SetInt(row, "MaxMemory", max)
	mcp.SetInt(row, "MinMemory", min)

	rows, err := s.store.List()
	if err != nil {
		return "读取注册表失败: " + err.Error(), true
	}
	for i, r := range rows {
		if strings.EqualFold(mcp.GetStr(r, "Id"), mcp.GetStr(row, "Id")) {
			rows[i] = row
		}
	}
	if err := s.store.Save(rows); err != nil {
		return "保存失败: " + err.Error(), true
	}
	return "已更新：\n" + mcp.Describe(s.rt, row), false
}

func (s *server) readProperties(server string) string {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr
	}
	path := filepath.Join(mcp.GetStr(row, "Directory"), "server.properties")
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("server.properties 不存在（%s）。首次启动服务器后会自动生成。", path)
	}
	return string(b)
}

func (s *server) setProperty(server, key, value string) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	if s.rt.IsRunning(mcp.GetStr(row, "Id")) {
		return "请先 stop_server，再修改配置。", true
	}
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, "=\r\n\x00") {
		return "属性键无效。", true
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return "属性值不能包含换行。", true
	}
	path := filepath.Join(mcp.GetStr(row, "Directory"), "server.properties")
	var lines []string
	if b, err := os.ReadFile(path); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			lines = append(lines, strings.TrimRight(l, "\r"))
		}
	}
	replaced := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			continue
		}
		if k, _, ok := strings.Cut(t, "="); ok && strings.TrimSpace(k) == key {
			lines[i] = key + "=" + value
			replaced = true
			break
		}
	}
	if !replaced {
		lines = append(lines, key+"="+value)
	}
	content := strings.Join(lines, "\n")
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "写入失败: " + err.Error(), true
	}
	return fmt.Sprintf("已设置 %s=%s（%s）。重启服务器后生效。", key, value, path), false
}

func (s *server) listFiles(server string) string {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr
	}
	dir := mcp.GetStr(row, "Directory")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "目录不存在或无法读取: " + dir
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "目录 %s：\n", dir)
	dirs, files := 0, 0
	for _, e := range entries {
		if e.IsDir() && dirs < 30 {
			dirs++
			fmt.Fprintf(&sb, "[目录] %s\n", e.Name())
		}
	}
	for _, e := range entries {
		if !e.IsDir() && files < 50 {
			files++
			if info, err := e.Info(); err == nil {
				fmt.Fprintf(&sb, "[文件] %s (%.1f KB)\n", e.Name(), float64(info.Size())/1024)
			}
		}
	}
	return sb.String()
}

func (s *server) listMcVersions(ctx context.Context, typ string) string {
	switch strings.ToLower(typ) {
	case "vanilla":
		all, latest, err := mcp.VanillaVersions(ctx)
		if err != nil {
			return "在线查询失败: " + err.Error()
		}
		var releases []string
		for _, v := range all {
			if isReleaseVersion(v) {
				releases = append(releases, v)
			}
			if len(releases) >= 30 {
				break
			}
		}
		return fmt.Sprintf("Vanilla 支持 %d 个版本（在线）。最新正式版 %s，最近版本：\n- %s",
			len(all), latest, strings.Join(releases, "\n- "))
	case "paper", "purpur", "fabric":
		groups, err := stypes.ListVersions(ctx, strings.Title(strings.ToLower(typ)))
		if err != nil {
			return "在线查询失败: " + err.Error()
		}
		var lines []string
		for _, g := range groups {
			lines = append(lines, "【"+g.Title+"】")
			for _, it := range g.Items {
				if len(lines) > 32 {
					break
				}
				badge := ""
				if it.Badge != "" {
					badge = "（" + it.Badge + "）"
				}
				lines = append(lines, "- "+it.Version+badge)
			}
		}
		return fmt.Sprintf("%s 支持的版本（在线）：\n%s", typ, strings.Join(lines, "\n"))
	default:
		return fmt.Sprintf("%s 尚未在 Go 版接入（目前支持 Vanilla / Paper）。可用 list_server_types 查看支持状态。", typ)
	}
}

func isReleaseVersion(v string) bool {
	for _, c := range v {
		if c != '.' && (c < '0' || c > '9') {
			return false
		}
	}
	return strings.Contains(v, ".")
}

func (s *server) listBuilds(ctx context.Context, typ, mcVersion string) string {
	switch strings.ToLower(typ) {
	case "vanilla":
		return "Vanilla 使用官方 server.jar，无构建概念，create_server 时 build 填 latest 即可。"
	case "paper":
		if mcVersion == "" {
			return "缺少参数 mcVersion。"
		}
		builds, err := mcp.PaperBuilds(ctx, mcVersion)
		if err != nil {
			return "查询失败: " + err.Error()
		}
		if len(builds) == 0 {
			return fmt.Sprintf("Paper 不支持 MC %s（没有可用构建）。", mcVersion)
		}
		latest := builds[0].ID // Fill API 降序返回，最新在前
		return fmt.Sprintf("Paper 在 MC %s 下有 %d 个构建，最新构建 %d。创建时 build 填 latest 或具体构建号。",
			mcVersion, len(builds), latest)
	case "purpur":
		if mcVersion == "" {
			return "缺少参数 mcVersion。"
		}
		var v struct {
			Builds struct {
				Latest string   `json:"latest"`
				All    []string `json:"all"`
			} `json:"builds"`
		}
		if err := stypes.GetJSON(ctx, "https://api.purpurmc.org/v2/purpur/"+mcVersion, &v); err != nil {
			return "查询失败: " + err.Error()
		}
		if v.Builds.Latest == "" {
			return fmt.Sprintf("Purpur 不支持 MC %s（没有可用构建）。", mcVersion)
		}
		return fmt.Sprintf("Purpur 在 MC %s 下有 %d 个构建，最新构建 %s。创建时 build 填 latest 或具体构建号。",
			mcVersion, len(v.Builds.All), v.Builds.Latest)
	case "fabric":
		return "Fabric 无构建概念（loader 自动选最新稳定版），create_server 时 build 填 latest 即可。"
	default:
		return fmt.Sprintf("%s 尚未在 Go 版接入。", typ)
	}
}

// ---------- 备份 ----------

func (s *server) backupServer(ctx context.Context, server, name string) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	id := mcp.GetStr(row, "Id")
	dir := mcp.GetStr(row, "Directory")
	if dir == "" {
		return "实例未配置目录。", true
	}
	running := s.rt.IsRunning(id)
	if running {
		// 防止备份到写到一半的区域文件
		_ = s.rt.SendCommand(id, "save-off")
		_ = s.rt.SendCommand(id, "save-all flush")
		time.Sleep(3 * time.Second)
	}
	bctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	info, err := backup.Create(bctx, dir, orDefault(name, "manual"))
	cancel()
	if running {
		_ = s.rt.SendCommand(id, "save-on")
	}
	if err != nil {
		return "备份失败: " + err.Error(), true
	}
	if removed, _ := backup.Prune(dir, 10); len(removed) > 0 {
		s.rt.LogLinef(id, "[备份] 已按保留策略清理 %d 个旧备份", len(removed))
	}
	return fmt.Sprintf("备份完成：%s（%.1f MB，%s）\n位置: %s", info.File, info.SizeMB, info.Created, info.FullPath), false
}

func (s *server) listBackups(server string) string {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr
	}
	list, err := backup.List(mcp.GetStr(row, "Directory"))
	if err != nil {
		return "读取备份失败: " + err.Error()
	}
	if len(list) == 0 {
		return "（还没有备份）用 backup_server 创建。"
	}
	var sb strings.Builder
	for _, b := range list {
		fmt.Fprintf(&sb, "- %s · %.1f MB · %s\n", b.File, b.SizeMB, b.Created)
	}
	return sb.String()
}

func (s *server) restoreBackup(ctx context.Context, server, file string, confirm bool) (string, bool) {
	row, errStr := s.findOrErr(server)
	if errStr != "" {
		return errStr, true
	}
	id := mcp.GetStr(row, "Id")
	dir := mcp.GetStr(row, "Directory")
	if file == "" {
		return "缺少参数 file（备份文件名，用 list_backups 查看）。", true
	}
	if s.rt.IsRunning(id) {
		return "实例正在运行，请先 stop_server 再还原。", true
	}
	if !confirm {
		return fmt.Sprintf("还原「%s」会覆盖当前世界文件（还原前会自动先做保护性备份）。确认请传 confirm=true。", file), true
	}
	if _, err := backup.Create(ctx, dir, "pre-restore"); err != nil {
		return "保护性备份失败: " + err.Error(), true
	}
	count, err := backup.Restore(ctx, dir, file)
	if err != nil {
		return "还原失败: " + err.Error(), true
	}
	return fmt.Sprintf("已从「%s」还原 %d 个文件。\n可用 start_server 重新启动。", file, count), false
}
