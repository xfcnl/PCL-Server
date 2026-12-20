# PCL Server 第三方服务器管理版

由 xfcnl 基于龙腾猫跃的 Plain Craft Launcher (PCL) 独立二次创作，非官方产品。[赞助原作者](https://meloong.com/afd/a/LTCat) · [Beta 1 使用说明与限制](docs/beta-1.md)

> 🚧 **架构重构进行中**：项目正在从 .NET 方案（`PCL.Server.*`，保留为 Beta 1 归档）迁移到 **Go 守护进程 + Web 界面 + WebView 客户端壳** 的新架构（见 [`daemon/`](daemon/README.md)）。新路线图见下方「现行路线图」，.NET 旧路线图已归档。

当前测试范围为 Windows x64 桌面端。下文包含开发目标，未全部交付。Web 管理 API 尚无完整鉴权，请勿对公网开放。

[![.NET 8](https://img.shields.io/badge/.NET-8.0-512BD4?logo=dotnet)](https://dotnet.microsoft.com/)
[![Avalonia](https://img.shields.io/badge/Avalonia-11.2-9A4DFF?logo=avalonia)](https://avaloniaui.net/)
[![ASP.NET Core](https://img.shields.io/badge/ASP.NET%20Core-8.0-512BD4?logo=aspnetcore)](https://dotnet.microsoft.com/apps/aspnet)
[PCL 分发有限许可](LICENCE)

基于 .NET 8 的跨平台 Minecraft 服务器管理工具，支持 Vanilla/Paper/Fabric/Forge/NeoForge/Mohist/Purpur 等全品类服务端，提供桌面端和 Web 端双界面。

## ✨ 特性

### 🎮 全品类服务端支持

- **Vanilla** - 原版服务端
- **Paper / Purpur / Folia** - 高性能插件服务端 (Paper 系)
- **Fabric / Quilt** - 轻量级模组加载器
- **Forge / NeoForge** - 经典/新版模组加载器
- **Mohist** - 插件+模组混合端
- **Spigot / Sponge** - 经典插件平台

### 🖥️ 双界面模式

| 桌面端 (Avalonia)            | Web 端 (ASP.NET Core + Bootstrap) |
| ---------------------------- | --------------------------------- |
| 原生跨平台 (Win/Linux/macOS) | 浏览器访问，适合远程管理          |
| 单文件原生发布               | Docker 部署，支持反向代理         |
| 系统托盘、原生菜单           | SignalR 实时控制台                |
| 离线可用                     | 多用户协作 (规划中)               |

### ⚙️ 核心功能

- **一键下载** - 自动获取最新/指定版本服务端核心
- **智能 Java 管理** - 自动检测、版本匹配、自动下载 Mojang 官方 Java
- **启动参数构建** - JVM 参数、游戏参数、内存配置可视化编辑
- **实时控制台** - 彩色输出、命令发送、日志搜索
- **插件/模组管理** - 拖拽安装、启用禁用、版本检查
- **备份系统** - 完整/增量/世界/配置备份，一键恢复
- **版本隔离** - 每个服务器独立游戏目录，互不干扰

## 🚀 快速开始

### Go 守护进程（新架构，重构中）

```bash
git clone https://github.com/xfcnl/PCL-Server.git
cd PCL-Server/daemon
go build -o pcldaemon.exe .
./pcldaemon.exe
# 用日志打印的带 token 地址打开 http://127.0.0.1:8787/?token=…
```

需要 Go 1.23+；依赖已收进 `third_party/`，clone 即可编译。详见 [daemon/README.md](daemon/README.md)。

### 桌面端（.NET Beta 1，归档）

```bash
# 安装 .NET 8 SDK
git clone https://github.com/xfcnl/PCL-Server.git
cd PCL-Server
dotnet run --project PCL.Server.Desktop
```

### Web 端 (Docker)

```bash
# 使用 docker-compose 一键启动
docker-compose up -d

# 访问 http://localhost:8080
```

### Web 端 (源码运行)

```bash
dotnet run --project PCL.Server.Web
# 访问 http://localhost:5000 (HTTP) 或 https://localhost:5001 (HTTPS)
```

## 📦 项目结构

```text
PCL-Server/
├── daemon/                   # 🚧 新架构：Go 守护进程 + Web 界面 + 客户端壳
│   ├── main.go               # 守护进程入口（令牌鉴权）
│   ├── internal/api/         # HTTP API + SSE 日志流 + 内嵌前端
│   ├── internal/daemon/      # 实例生命周期、版本下载
│   ├── cmd/pclclient/        # Windows WebView2 客户端壳
│   └── third_party/          # 收录的依赖（go-webview2 等）
├── PCL.Server.Core/          # （归档）.NET 核心共享库
│   ├── Minecraft/            # 版本、实例、文件夹、组件模型
│   ├── Java/                 # Java 检测、选择、下载
│   ├── Download/             # 下载管线 (NetFile, LoaderTask, ServerDownloader)
│   └── Launch/               # 启动参数构建
├── PCL.Server.Desktop/       # （归档）Avalonia 桌面端
├── PCL.Server.Web/           # （归档）ASP.NET Core Web API + 前端
└── PCL.Server.Tests/         # （归档）.NET 单元测试
```

## 🔧 核心库 API 示例

```csharp
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.Java;
using PCL.Server.Core.Launch;
using PCL.Server.Core.Download;

// 创建实例管理器
var folderManager = new McFolderManager();
var javaManager = new JavaManager();

// 初始化 Java
await javaManager.InitializeAsync();

// 创建服务器实例
var instance = new McInstance("myserver", folderManager.SelectedFolder);
instance.Load();

// 选择合适的 Java
var java = javaManager.SelectJavaForInstance(instance);

// 构建启动参数
var builder = new LaunchArgumentBuilder(instance, java, new LaunchOptions
{
    MaxMemory = 4096,
    MinMemory = 1024,
    CustomJvmArgs = new[] { "-XX:+UseG1GC" }
}, loginResult);

var args = builder.Build();
// args.JavaExecutable, args.JvmArgs, args.GameArgs, args.WorkingDirectory

// 下载 Paper 服务端
var downloader = ServerDownloaderFactory.Create(ServerType.Paper);
var versions = await downloader.GetVersionsAsync("1.20.4");
await downloader.DownloadAsync("1.20.4", versions[0].Build, "/path/to/server.jar");
```

## 🧪 运行测试

```bash
dotnet test PCL.Server.Tests
```

测试覆盖：

- `McVersion` 版本比较、Drop 序数转换
- `JavaVersionRange` 版本范围交集、包含判断
- `NetFile` / `FileChecker` 下载 URL 生成、校验逻辑
- `LaunchArguments` 启动参数构建

## 📋 路线图

### 现行路线图（Go 守护进程重构）

> 新架构：`daemon/` 目录下的 Go 模块 —— 守护进程（启停/控制台/配置/下载/备份）+ 内嵌 Web 界面 + WebView 客户端壳。
> 详见 [daemon/README.md](daemon/README.md)。

#### G0: Go 守护进程 MVP（✅ 已完成）

- [x] 合并贡献者 MVP（YrqSpace/PCL-xf）：Go daemon + SSE 日志流 + 内嵌 Web 界面
- [x] 安全重构：访问令牌鉴权（`daemon.token`）、CSRF 防护
- [x] 健壮性重构：优雅停止（stdin `stop` → 超时才 Kill，防坏档）
- [x] EULA 显式同意（不再代用户签约）
- [x] Vanilla 服务端下载：官方源 + BMCLAPI 镜像回退、SHA1 边下边校验、并发原子认领
- [x] 状态机：stopped / starting（日志 `Done` 识别）/ running / stopping
- [x] server.properties 编辑器、config.json 管理
- [x] Windows WebView2 客户端壳（自动拉起守护进程、自动带令牌）
- [x] 依赖收进 `third_party/`（clone 即编译，无外部网络依赖）

#### G1: 实例管理补全（进行中）

- [ ] 备份系统：停服快照 + zip 归档 + 保留策略 + 一键还原
- [ ] 多实例管理：instance 集合 CRUD / 切换 / 各自启停
- [ ] Go 单元测试 + CI（GitHub Actions：build + vet + test）

#### G2: 服务端类型扩展

- [ ] Paper / Purpur / Fabric 下载接入
- [ ] Forge / NeoForge（安装器流程：先跑安装器再生成 server.jar）
- [ ] 插件 / 模组管理（目录扫描、启用禁用）
- [ ] 智能Java 管理：检测、版本匹配、自动下载

#### G3: 分发与高级功能

- [ ] macOS（WKWebView）/ Linux（WebKitGTK）客户端壳
- [ ] Docker 镜像 + 单文件发布（含客户端与守护进程打包）
- [ ] 计划任务（定时备份 / 重启 / 更新检查）
- [ ] 资源监控（CPU / 内存 / 玩家数）

### 归档：旧路线图（.NET 方案，已暂停）

> 以下为 Beta 1 之前的 .NET 路线图，代码保留在 `PCL.Server.*` 各项目中，待 Go 架构稳定后再评估是否回归或继续精简。

#### Phase 0: 基建与核心库迁移（✅ 代码完成，验收中断）

- [x] Solution 结构、核心库 .NET 8 迁移
- [x] McVersion/McComponents/McInstallManifest 纯 C# 重写
- [x] 下载管线 (NetFile, FileChecker, LoaderTask/Combo)
- [x] Java 管理 (检测、选择、自动下载)
- [x] 实例/版本管理 (继承链解析、库合并)
- [x] 启动参数构建 (JVM/Game args、原生库解压)
- [x] 服务器类型下载器 (Vanilla/Paper/Purpur/Fabric/Forge/NeoForge/Mohist)
- [x] 新增下载回退、取消、实例继承、目录锁及 Java 清单测试
- [ ] Windows / Linux / macOS 上通过 `dotnet test PCL.Server.Tests -c Release`
- [ ] NuGet 打包并在独立项目验证引用

#### Phase 1-3（未开始）

- [ ] 桌面端 MVP / Web 端 MVP / 高级功能（计划任务、多服务器编排、资源监控、权限系统）—— 均 |转入上方 G 系列路线图

## 🤝 贡献指南

1. Fork 本仓库
2. 创建特性分支 (`git checkout -b feature/amazing-feature`)
3. 提交更改 (`git commit -m 'Add amazing feature'`)
4. 推送分支 (`git push origin feature/amazing-feature`)
5. 发起 Pull Request

## 📄 许可证

《PCL 分发有限许可》及《PCL 存储库合理使用指南》，详见 [LICENCE](LICENCE)。

## 👤 作者

**xiaofen** (lm-xiao-fen)

- B站: [3494372658121066](https://space.bilibili.com/3494372658121066)
- YouTube: [@lm-xiao-fen](https://youtube.com/@lm-xiao-fen)
- Email: <G114514g@yeah.net>

> 一个初中生写的 AI 辅助项目，代码由 AI 生成，README 由人工吐槽 w

