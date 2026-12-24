# PCL Server 第三方服务器管理版

由 xfcnl 基于龙腾猫跃的 Plain Craft Launcher (PCL) 独立二次创作，非官方产品。[赞助原作者](https://meloong.com/afd/a/LTCat)

> 🏗️ **架构**：Go 守护进程（下载 / 启停 / 控制台 / 配置 / 备份）+ 内嵌 Web 界面 + WebView 客户端壳（网页套客户端）。
> 旧 .NET 方案（Avalonia 桌面端 + ASP.NET Core Web）已归档至 [`archive/dotnet`](https://github.com/xfcnl/PCL-Server/tree/archive/dotnet) 分支，本仓库主线只保留 Go 与前端代码。

[PCL 分发有限许可](LICENCE)

## ✨ 当前能力（daemon/）

- **实例管理**：启动 / 优雅停止（stdin `stop` → 超时才强杀，不坏档）/ 状态机（stopped / starting / running / stopping）
- **实时控制台**：SSE 日志流（历史 + 实时 + 慢订阅丢帧不阻塞）、命令发送
- **资源监控**：`/api/status` 返回实例进程的 CPU 百分比（相对单核，支持多线程 >100%）、常驻内存（RSS）与虚拟内存（Windows 为提交大小），以及在线玩家数（解析控制台进出消息与 `list` 结果）；Web 启动页底部展示实时指标与最近 2 分钟曲线；跨平台采样（Windows `GetProcessTimes` / `GetProcessMemoryInfo`、Linux `/proc/<pid>/stat`、macOS `ps`）
- **服务端类型**：Vanilla / Paper / Purpur / Fabric / Forge / NeoForge。Forge / NeoForge 走安装器流程（下载 installer → 用匹配的 Java 运行 `--installServer` → 记录 `@libraries/.../win_args.txt`（或 `unix_args.txt`）启动）；安装器带 SHA-256 校验（NeoForge 预置各版本线最新稳定版校验值 + 在线 `.sha256` / `.sha1` 回退，官方 maven 国内不可达时由 BMCLAPI 代理）
- **Java 环境**：自动检测（PATH / JAVA_HOME / 常见安装目录 / 托管目录）、按 MC 版本匹配（8 / 16 / 17 / 21）、从 Adoptium 一键下载 Temurin JRE 到托管目录（国内优先清华 TUNA 镜像、API 不可达时直接走镜像目录，校验 SHA-256）
- **配置管理**：config.json 可视化编辑、server.properties 编辑器
- **模组与插件**：Modrinth 搜索 / 安装 / 启用禁用 / 删除（Fabric / Forge / NeoForge 走 `mods/`，Paper / Purpur / Folia 走 `plugins/`；按实例 MC 版本与加载器过滤、SHA1 校验、`.pcl-mods.json` 来源索引、升级自动替换旧版本）
- **安全**：访问令牌鉴权（自动生成 `daemon.token`）、CSRF 防护、EULA 显式同意
- **客户端壳**：Windows WebView2 单文件客户端（一个 `pclclient.exe`：内嵌 WebView2 安装包、缺 Runtime 自动静默安装、双击拉起自身守护进程、高 DPI 适配、自动带令牌、蓝色系配色/毛玻璃界面、托盘最小化、窗口状态记忆、更新检查）；macOS / Linux 壳规划中

## 🚀 快速开始

需要 **Go 1.23+**（依赖已收进 `third_party/`，clone 后无需额外网络请求）。

```bash
git clone https://github.com/xfcnl/PCL-Server.git
cd PCL-Server/daemon

# 启动守护进程（首次自动生成访问令牌）
go build -o pcldaemon.exe .
./pcldaemon.exe
# 用日志打印的完整地址打开：http://127.0.0.1:8787/?token=<daemon.token 内容>

# （可选）构建 Windows 客户端壳（-H=windowsgui：GUI 子系统，不弹黑框控制台）
go build -ldflags "-H=windowsgui" -o pclclient.exe ./cmd/pclclient
./pclclient.exe
```

详见 [daemon/README.md](daemon/README.md)。

## 📦 项目结构

```text
PCL-Server/
├── daemon/                   # Go 守护进程模块
│   ├── main.go               # 入口（-addr / -config / -token，令牌生成）
│   ├── internal/api/         # HTTP API + SSE 日志流 + 鉴权中间件 + 内嵌前端
│   │   └── web/              # 前端：index.html / app.js / style.css（PCL 风格）
│   ├── internal/daemon/      # 实例生命周期、版本下载与校验
│   ├── cmd/pclclient/        # Windows WebView2 客户端壳
│   ├── third_party/          # 收录的依赖（go-webview2 / go-winloader / x-sys）
│   └── README.md             # 模块说明（安全模型、状态机、API）
├── docs/                     # 文档（含 Beta 1 归档说明）
└── AGENTS.md                 # 智能体协作指南
```

## 📋 路线图

> 旧 .NET 路线图（Phase 0-3）随代码一起归档在 [`archive/dotnet`](https://github.com/xfcnl/PCL-Server/tree/archive/dotnet) 分支。

### G0: Go 守护进程 MVP（✅ 已完成）

- [x] 合并贡献者 MVP（YrqSpace/PCL-xf）：Go daemon + SSE 日志流 + 内嵌 Web 界面
- [x] 安全重构：访问令牌鉴权、CSRF 防护
- [x] 健壮性重构：优雅停止（防坏档）、EULA 显式同意
- [x] Vanilla 下载：镜像回退、SHA1 校验、并发原子认领
- [x] 状态机 + server.properties 编辑 + WebView2 客户端壳
- [x] 依赖收进 `third_party/`（clone 即编译）

### G1: 实例管理补全（✅ 已完成）

- [x] 备份系统：zip 归档（跳过 logs/lock）+ 保留最新 10 份 + 一键还原（含保护性备份、zip-slip 防护）
- [x] 运行中备份：自动 save-off / save-all flush / save-on，不坏档
- [x] 备份接入 Web 界面（版本设置页）与 MCP（backup_server / list_backups / restore_backup）
- [x] Go 单元测试（backup / mcp store / daemon manager）+ CI（GitHub Actions：ubuntu + windows 矩阵，fmt/build/vet/test）
- [x] 多实例管理：注册表统一（desktop-servers.json，与 .NET 版互通）、Hub 集合、API 全接口带 server 参数、
      前端实例切换器、旧 config.json 自动导入、退出时 StopAll

### G2: 服务端类型扩展（✅ 已完成）

- [x] 共享包 `internal/servertypes`：类型元数据 + 版本列表 + 下载解析（daemon 与 MCP 共用）
- [x] Paper 下载接入（Fill API v3，旧 v2 已被官方 410 下线，SHA256 校验）
- [x] Purpur 下载接入（purpurmc.org v2）
- [x] Fabric 下载接入（meta v2，loader/installer 自动选最新稳定版）
- [x] Web 下载页多类型：侧栏 Vanilla/Paper/Purpur/Fabric/Forge/NeoForge 分类切换
- [x] 进程树击杀：Fabric/Forge 类启动器（父 JVM 拉子 JVM）停止时整树清除，不再留孤儿
- [x] Forge / NeoForge（安装器流程：`java -jar installer --installServer` → 生成 `libraries/` 与启动参数文件，启动时用 `@.../win_args.txt`（或 unix_args.txt）+ `nogui`；Web / API / MCP 均已接入）
- [x] 模组管理（Modrinth 搜索 / 安装 / 启用禁用 / 删除，SHA1 校验；按实例 MC 版本与加载器过滤，来源索引 + 升级自动替换旧版本）
- [x] 插件管理（Paper / Purpur / Folia 走 `plugins/`，启用禁用 / 删除 / Modrinth 插件搜索安装）
- [x] MCP 模组 / 插件工具：list_mods / search_mods / list_mod_versions / install_mod / toggle_mod / remove_mod
- [x] 智能 Java 管理：检测（PATH / JAVA_HOME / 常见目录 / 托管目录）、版本匹配（8 / 16 / 17 / 21，自动选择优先完全一致）、自动下载（Adoptium Temurin JRE → 托管目录，国内走清华镜像、校验 SHA-256；Web「版本设置 → Java 环境」+ `/api/java` + MCP `install_java`）

### G3: 分发与高级功能

- [ ] macOS（WKWebView）/ Linux（WebKitGTK）客户端壳
- [ ] Docker 镜像 + 单文件发布（守护进程 + 客户端）
- [ ] 计划任务（定时备份 / 重启 / 更新检查）
- [x] 资源监控（CPU / 内存 / 玩家数）

## 🤝 贡献指南

1. Fork 本仓库
2. 创建特性分支 (`git checkout -b feat/amazing-feature`)
3. 提交更改（Conventional Commits：`feat(daemon): ...`）
4. 发起 Pull Request

> Go 代码请保证 `go build ./...`、`go vet ./...`、`gofmt` 全绿。

## 📄 许可证

《PCL 分发有限许可》及《PCL 存储库合理使用指南》，详见 [LICENCE](LICENCE)。

## 👤 作者

**xiaofen** (lm-xiao-fen)

- B站: [3494372658121066](https://space.bilibili.com/3494372658121066)
- YouTube: [@lm-xiao-fen](https://youtube.com/@lm-xiao-fen)
- Email: <G114514g@yeah.net>

> 一个初中生写的 AI 辅助项目，代码由 AI 生成，README 由人工吐槽 w
