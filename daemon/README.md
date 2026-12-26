# PCL 服务器面板（Go 守护进程 MVP）

基于 Plain Craft Launcher（PCL）二次创作的 Minecraft 服务器管理面板。

**架构**：前后端分离 —— 后端 **Go 守护进程**（启停 / 状态 / 实时日志 / 配置 / 版本下载），前端**网页 + 客户端壳**（WebView）。

当前为 **MVP**：单实例管理 + SSE 日志流 + Vanilla 版本下载（SHA1 校验）+ server.properties 编辑。

## 快速开始

需要 **Go 1.23+**（依赖已收进 `third_party/`，clone 后无需额外网络请求）。

```bash
# 1. 启动守护进程（首次自动生成访问令牌 daemon.token）
cd daemon
go build -o pcldaemon.exe .
./pcldaemon.exe

# 2. 用日志打印的完整地址打开（含 token）
#    http://127.0.0.1:8787/?token=<daemon.token 内容>

# 3.（可选）构建 Windows 客户端壳（-H=windowsgui：GUI 子系统，不弹黑框控制台）
go build -ldflags "-H=windowsgui" -o pclclient.exe ./cmd/pclclient
./pclclient.exe   # 自动拉起守护进程并带 token 打开界面
```

## 安全模型（v0.2 重构）

- **访问令牌**：所有接口需要 `?token=` 或 `X-PCL-Token` 头；令牌首次启动自动生成，写入 `daemon.token`（0600），并打印在启动日志里。
- **CSRF**：令牌是秘密，跨站页面无法伪造；前端统一走 `api()` 包装附加 `X-PCL-Token` 自定义头。
- **EULA**：下载服务端必须在前端勾选同意 Minecraft EULA（`agreeEula=true`），守护进程绝不代签。
- **优雅停止**：`/api/stop` 先向服务器 stdin 发送 `stop`，等待最多 20 秒让世界保存，超时才强制结束，避免存档损坏。
- **下载完整性**：按 Mojang 官方清单的 SHA1 边下边校验，不匹配即删除重报错。
- **下载并发**：任务原子认领（`BeginDownload`），并发请求直接 409。

## API 一览

| 方法     | 路径              | 说明                                                                                       |
| -------- | ----------------- | ------------------------------------------------------------------------------------------ |
| GET      | `/api/status`     | 状态、资源与玩家：`{status, pid, config, downloadBusy, players, playerCount, stats?}`；`stats` 仅在运行中且采样可用时出现（`cpuPercent` 相对单核 / `rssBytes` / `vmsBytes` / `sampledAt`），`players` 为控制台解析出的在线玩家数组 |
| POST     | `/api/start`      | 启动服务器实例                                                                             |
| POST     | `/api/stop`       | 优雅停止（stdin `stop` → 超时强杀）                                                        |
| GET      | `/api/logs`       | SSE 实时日志流（先发 `history` 事件）                                                      |
| POST     | `/api/command`    | 发送控制台命令：`{"command":"list"}`                                                       |
| GET/POST | `/api/config`     | 读取 / 保存实例配置（写回 config.json，仅停止状态）                                        |
| GET/POST | `/api/properties` | 读取 / 保存 server.properties                                                              |
| GET      | `/api/instances`  | 实例列表（当前单实例）                                                                     |
| GET      | `/api/versions`   | 版本分组列表（官方源 + BMCLAPI 镜像回退，10 分钟缓存）                                     |
| POST     | `/api/download`   | 下载服务端并注册新实例：`{type, version, name, build, dir, agreeEula, autoStart}`；`dir` 留空用默认目录，非空须为绝对路径 |
| GET      | `/api/mods/search` | Modrinth 搜索：`?q=&mc=&type=mod\|plugin&limit=&offset=&server=`；带 `server` 时按实例类型搜模组 / 插件并默认用实例 MC 版本 |
| GET      | `/api/mods/versions` | 对实例可用的版本列表：`?project_id=&server=`（按实例 MC 版本 + 加载器过滤）              |
| GET      | `/api/mods/list`  | 实例已装模组 / 插件（启用 / 禁用 + 来源信息）：`?server=`                                  |
| POST     | `/api/mods/install` | 安装模组 / 插件（异步，同模组旧版本自动替换）：`{server, project_id, version_id}`          |
| POST     | `/api/mods/toggle` | 启用 / 禁用：`{server, file}`                                                               |
| POST     | `/api/mods/remove` | 删除：`{server, file}`                                                                      |
| GET      | `/api/java`       | Java 环境：`?server=` 附带该实例需要的版本与自动匹配结果，`refresh=1` 强制重新检测                |
| POST     | `/api/java/install` | 下载并安装指定主版本的 Adoptium Temurin JRE（异步）：`{major}`，进度见 `/api/java` 与日志流        |
| POST     | `/api/shutdown`   | 优雅停止所有实例并退出守护进程（客户端「退出」时调用）                                      |

> 除 SSE 外建议用 `X-PCL-Token` 头；SSE 用 `?token=`。

## config.json

放在守护进程运行目录，字段均可选：

```json
{
  "name": "我的 Paper 服",
  "javaPath": "C:\\Program Files\\Java\\jdk-21\\bin\\java.exe",
  "serverDir": "D:\\servers\\paper",
  "jar": "server.jar",
  "jvmArgs": "-XX:+UseG1GC",
  "maxRamMb": 4096,
  "minRamMb": 1024
}
```

- `name`：实例显示名；空则用 jar 名
- `javaPath`：java 可执行文件；空则用 PATH 里的 `java`
- `serverDir`：服务器根目录；空则当前目录
- `jar`：服务端 jar 文件名；默认 `server.jar`
- `jvmArgs`：追加 JVM 参数（插在内存参数和 `-jar` 之间）
- `maxRamMb` / `minRamMb`：内存上限 / 初始值（MiB）

## 状态机

```text
stopped --start--> starting --日志出现 "Done (...)"--> running
   ^                    |                                |
   |                    +-------- 进程退出 --------------+
   +------------- stop（stdin "stop" → 20s 超时 Kill）-- stopping
```

## 客户端壳（WebView 打包）

前端就是网页，可用系统 WebView 包成客户端：

- **Windows**：WebView2（Win10/11 自带）—— 已实现，见 `cmd/pclclient`（仅 Windows 构建）
- **macOS**：WKWebView（WebKit）—— 计划中
- **Linux**：WebKitGTK（WebKit）—— 计划中

Windows 客户端是**单文件** `pclclient.exe`：双击后端口没在听就以 `-daemon` 参数拉起**自身**作为守护进程（独立后台进程，窗口关掉服务照跑），再开 WebView2 窗口并自动带上 `daemon.token`；首次运行若系统缺 WebView2 Runtime，会释放内嵌的安装包并静默安装；内置 Per-Monitor DPI 适配（高 DPI 不糊）。也可直接用 `-daemon` 当守护进程运行（日志落 `daemon.log`）。

> 编译请加 `-ldflags "-H=windowsgui"`（见上方命令），否则控制台子系统会让它弹一个**黑框控制台窗口**；GUI 版日志统一写 `client.log` / `daemon.log`。

客户端壳还带：

- **托盘图标**：右键菜单「显示主窗口 / 检查更新 / 退出」，双击图标恢复窗口
  - ⚠️ 从**低完整性**终端（如受限的 IDE/工具箱终端）或与 explorer 完整性不一致的权限启动时，Windows 会拒绝 `Shell_NotifyIconW`（Access is denied），托盘加不上；客户端**启动时自动通过 UAC 以管理员身份重启自身**，提权后即可正常挂托盘（取消 UAC 则回退「最小化到任务栏」）
- **关闭询问**：点 X 时弹窗问「是否最小化到托盘？」——选「是」隐藏窗口继续后台运行（服务器不停）；选「否」**退出程序**：客户端退出，并请求守护进程 `/api/shutdown` 优雅停止所有实例后一起退出（不再残留 `pclclient.exe -daemon` 进程）
  - 托盘不可用时（见上）弹窗改为「是否最小化到任务栏继续后台运行？」，选是则最小化窗口
- **窗口状态记忆**：位置 / 大小 / 最大化状态存 `client-state.json`，下次启动恢复（越界自动拉回屏幕内）
- **更新检查**：启动时后台请求 GitHub Release API，有新版本弹窗提示并可打开下载页；托盘菜单可手动检查
- **诊断日志**：GUI 双击没有控制台，关键事件（子类化、托盘结果、关闭弹窗、退出流程）落 `client.log`

## 依赖管理

`third_party/` 内以源码形式收录依赖，通过 `go.mod` 的 `replace` 指向本地目录，**无 go.sum、无外部网络依赖**：

| 目录                       | 来源                         | 用途                              |
| -------------------------- | ---------------------------- | --------------------------------- |
| `third_party/go-webview2`  | github.com/jchv/go-webview2  | Windows WebView2 壳               |
| `third_party/go-winloader` | github.com/jchv/go-winloader | go-webview2 依赖                  |
| `third_party/x-sys`        | golang.org/x/sys v0.30.0     | go-webview2 依赖（仅 windows 包） |

## MCP 服务器（pclmcp）

`cmd/pclmcp` 是 Go 版 MCP 服务器（stdio JSON-RPC，无第三方依赖），供 AI 助手直接管理服务器实例：

```bash
go build -o pclmcp.exe ./cmd/pclmcp
```

- **27 个工具**：list_servers / get_server_info / list_server_types / remove_server / list_java / install_java / start_server / stop_server / restart_server / send_command / read_console / update_server_settings / read_server_properties / set_server_property / list_server_files / list_mc_versions / list_builds / backup_server / list_backups / restore_backup / list_mods / search_mods / list_mod_versions / install_mod / toggle_mod / remove_mod / create_server
- **数据兼容**：读写与 .NET 版相同的注册表 `%LOCALAPPDATA%\PCL.Server\desktop-servers.json`（可用 `PCL_DESKTOP_DATA` 覆盖），旧实例无缝接管
- **Java 环境**（`internal/javaenv`，daemon 与 MCP 共用）：检测 PATH / JAVA_HOME / 常见安装目录 / 托管目录；按 MC 版本匹配（8/16/17/21）；Adoptium Temurin JRE 自动下载（国内优先清华 TUNA 镜像 `PCL_ADOPTIUM_MIRROR` 可覆盖或设 `off` 关闭；托管目录 `PCL_JAVA_DIR` 可覆盖）
- **服务端支持**：Vanilla（官方源 + BMCLAPI 镜像 + SHA1 校验）、Paper（PaperMC API + SHA256 校验）、Purpur、Fabric、Forge、NeoForge（后两者走安装器流程，需要本机有匹配的 Java，可先用 `install_java` 安装；NeoForge 安装器带 SHA-256 校验：预置各版本线最新稳定版校验值 + 在线 `.sha256`/`.sha1` 回退）；其余类型规划中
- **进程管理**：优雅停止（stdin `stop` → 超时强杀）、环形控制台日志（2000 行）、`get_server_info` 附带运行中实例的 CPU / 内存与在线玩家

> 旧版 .NET MCP（PCL.Server.Mcp / PCL.Server.UiMcp）已随桌面端归档至 `archive/dotnet` 分支；
> UiMcp 针对 Avalonia 桌面端，主线 Web 界面可直接在浏览器验收，不再需要。

## 后续方向（对应根 README 路线图 G1-G3）

- **G1 实例管理补全**：备份（停服快照 + zip + 保留策略 + 还原）、多实例管理（CRUD / 切换 / 各自启停）、Go 单元测试 + CI
- **G2 服务端类型**（已完成）：Paper / Purpur / Fabric / Forge / NeoForge 接入；模组 / 插件管理（Modrinth）；智能 Java 管理（检测 / 版本匹配 / 自动下载）
- **G3 分发与高级**：macOS（WKWebView）/ Linux（WebKitGTK）客户端壳、Docker 镜像 + 单文件发布、计划任务（资源监控已完成）
