# PCL Server 第三方服务器管理版

由 xfcnl 基于龙腾猫跃的 Plain Craft Launcher (PCL) 独立二次创作，非官方产品。[赞助原作者](https://meloong.com/afd/a/LTCat) · [Beta 1 使用说明与限制](docs/beta-1.md)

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

### 桌面端

```bash
# 安装 .NET 8 SDK
# 克隆仓库
git clone https://github.com/xfcnl/PCL-Server.git
cd PCL-Server

# 运行桌面端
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
├── PCL.Server.Core/          # 核心共享库
│   ├── Minecraft/            # 版本、实例、文件夹、组件模型
│   ├── Java/                 # Java 检测、选择、下载
│   ├── Download/             # 下载管线 (NetFile, LoaderTask, ServerDownloader)
│   └── Launch/               # 启动参数构建
├── PCL.Server.Desktop/       # Avalonia 桌面端
├── PCL.Server.Web/           # ASP.NET Core Web API + 前端
│   ├── Controllers/          # REST API
│   ├── Hubs/                 # SignalR 实时通讯
│   ├── Services/             # 业务服务
│   └── wwwroot/              # 静态前端资源
├── PCL.Server.Tests/         # 单元测试
└── docker-compose.yml        # Docker 编排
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

### Phase 0: 基建与核心库迁移（实现中，待验收）

- [x] Solution 结构、核心库 .NET 8 迁移
- [x] McVersion/McComponents/McInstallManifest 纯 C# 重写
- [x] 下载管线 (NetFile, FileChecker, LoaderTask/Combo)
- [x] Java 管理 (检测、选择、自动下载)
- [x] 实例/版本管理 (继承链解析、库合并)
- [x] 启动参数构建 (JVM/Game args、原生库解压)
- [x] 服务器类型下载器 (Vanilla/Paper/Purpur/Fabric/Forge/NeoForge/Mohist)
- [x] 新增下载回退、取消、实例继承、目录锁及 Java 清单测试
- [x] 编写新旧版启动参数、条件规则、原生库分类器与解压排除项测试（待运行）
- [ ] Windows / Linux / macOS 上通过 `dotnet test PCL.Server.Tests -c Release`
- [ ] NuGet 打包并在独立项目验证引用（`.github/workflows/pcl-server-core.yml`）

### Phase 1: 桌面端 MVP

- [ ] Avalonia UI 完善 (服务器列表、详情、控制台)
- [ ] 启动/停止/重启流程集成
- [ ] 插件/模组拖拽安装
- [ ] 备份创建/恢复 UI
- [ ] 单文件发布配置

### Phase 2: Web 端 MVP

- [ ] REST API 完善 (CRUD、动作、WebSocket)
- [ ] Bootstrap 前端页面 (列表、详情、控制台、配置)
- [ ] SignalR 实时控制台
- [ ] Docker 镜像优化

### Phase 3: 高级功能

- [ ] 计划任务 (定时备份、重启、更新检查)
- [ ] 多服务器编排 (BungeeCord/Velocity 集成)
- [ ] 资源监控 (CPU/内存/网络/玩家数)
- [ ] 权限系统 (Web 端多用户)
- [ ] 插件/模组自动更新 (Modrinth/CurseForge API)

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

