# AGENTS.md — PCL Server Panel 开发指南

> **给后续会话/智能体的上手文档**  
> 请在每次新会话开始时阅读此文件，确保上下文连贯。

> ⚠️ **架构变更（重要）**：主线已重构为 **Go 守护进程 + Web 界面 + WebView 客户端壳**（见 `daemon/`）。下文关于 .NET（Avalonia / ASP.NET Core / PCL.Server.*）的内容仅适用于 `archive/dotnet` 归档分支，主线开发请以 `daemon/README.md` 为准。

---

## 1. 项目愿景

**PCL Server Panel** —— 基于 PCL 核心逻辑移植的跨平台 Minecraft 服务器管理面板。  
**核心能力**：下载/安装/启停/控制台/备份/插件模组管理，覆盖 Vanilla、Paper、Spigot、Fabric、Forge、NeoForge、Mohist、Purpur 七大服务端类型。  
**交付形态**：

- **桌面端**：Avalonia 11 + MVVM，原生单文件（Windows/Linux/macOS/ARM64）
- **Web 端**：ASP.NET Core 8 + SignalR + React 18 + Vite + xterm.js，PWA 支持
- **部署**：同一代码库产出单文件二进制 + Docker 镜像

---

## 2. 技术栈锁定表

| 层级     | 技术                                  | 版本/约束                                                                    |
| -------- | ------------------------------------- | ---------------------------------------------------------------------------- |
| 运行时   | .NET                                  | **8.0 LTS**（`global.json` 锁定）                                            |
| 共享库   | Class Library                         | `netstandard2.1` / `net8.0` 双目标                                           |
| 桌面 UI  | Avalonia                              | **11.x**（XAML + MVVM，CommunityToolkit.Mvvm）                               |
| Web API  | ASP.NET Core                          | Minimal API + JWT + SignalR                                                  |
| Web UI   | React                                 | **18** + TypeScript + Vite 5 + TailwindCSS 3                                 |
| 终端     | xterm.js                              | **5.x** + `@xterm/addon-fit` + `@xterm/addon-web-links`                      |
| 实时通信 | SignalR                               | Server/Client 同版本，自动重连                                               |
| 打包     | `dotnet publish`                      | `--self-contained -r <rid> -p:PublishSingleFile=true -p:PublishTrimmed=true` |
| 容器     | Docker                                | Multi-stage（SDK → runtime-deps），非 root 用户                              |
| 测试     | xUnit + FluentAssertions + Playwright | Core 单测 / API 集成测 / E2E 关键链路                                        |

---

## 3. 仓库结构（落地即用）

```text
PCL-Server/
├── src/
│   ├── PCL.Server.Core/              # 共享业务库 —— 核心迁移成果
│   │   ├── Models/                   # McVersion, ServerType, InstanceConfig, LaunchOptions...
│   │   ├── Download/                 # NetFile, FileChecker, LoaderTask/Combo, Resolvers
│   │   ├── Launch/                   # ArgumentBuilder, JavaManager, ProcessManager
│   │   ├── Instance/                 # InstanceStore, McInstance, FolderScanner
│   │   ├── ServerTypes/              # IVanilla, IPaper, IForge, IFabric, INeoForge, IMohist, IPurpur
│   │   └── Common/                   # Logger, Settings, Extensions, Result<T>
│   ├── PCL.Server.Desktop/           # Avalonia 桌面端
│   │   ├── Views/                    # *.axaml + *.axaml.cs（代码极少）
│   │   ├── ViewModels/               # MVVM：InstanceVM, ConsoleVM, DashboardVM...
│   │   ├── Services/                 # TrayService, AutoStartService, UpdateChecker
│   │   └── Assets/                   # Icons, Themes, Styles.axaml
│   ├── PCL.Server.WebApi/            # ASP.NET Core 后端
│   │   ├── Endpoints/                # MapInstances, MapConsole, MapFiles, MapMetrics
│   │   ├── Hubs/                     # ConsoleHub (SignalR)
│   │   ├── Auth/                     # JwtHandler, PermissionPolicy
│   │   ├── BackgroundServices/       # BackupCron, MetricsCollector, InstanceWatcher
│   │   └── Middleware/               # ExceptionHandling, RequestLogging
│   └── PCL.Server.WebUI/             # React 前端（独立 npm 工作区）
│       ├── package.json
│       ├── vite.config.ts
│       ├── tailwind.config.ts
│       └── src/
│           ├── pages/                # Dashboard, Instances, InstanceDetail, Console, Files, Settings
│           ├── components/           # ConsoleTerminal, FileTree, InstanceCard, Charts, Forms
│           ├── hooks/                # useInstances, useConsole, useWebSocket, useToast
│           ├── services/             # api.ts, signalr.ts, storage.ts
│           ├── store/                # Zustand: instances, ui, auth
│           └── types/                # 与 Core 共享的 DTO（通过 openapi 生成或手工同步）
├── tests/
│   ├── PCL.Server.Core.Tests/        # 单测：版本解析、下载 URL、启动参数、Java 选择
│   ├── PCL.Server.WebApi.Tests/      # 集成测：WebApplicationFactory + TestServer
│   └── PCL.Server.E2E.Tests/         # Playwright：创建→启动→控制台→停止→备份→还原
├── deploy/
│   ├── docker/
│   │   ├── Dockerfile                # 多阶段：build → runtime-deps → final
│   │   ├── docker-compose.yml        # 包含 app、nginx、watchtower
│   │   └── nginx.conf                # 反代 + 静态资源缓存 + WebSocket 升级
│   ├── systemd/
│   │   └── pcl-server.service        # Systemd 模板（EnvironmentFile=/etc/pcl-server/env）
│   └── packaging/
│       ├── build.ps1 / build.sh      # 一键构建三平台单文件 + 校验哈希
│       ├── create-dmg.sh             # macOS .app → DMG
│       └── sign.ps1                  # Windows 代码签名（可选）
├── docs/
│   ├── architecture.md               # 架构决策记录（ADR）
│   ├── api-spec.md                   # OpenAPI 3.0 / Scalar UI
│   ├── deployment.md                 # 部署指南（裸金属/Docker/K8s）
│   └── contributing.md               # 贡献规范
├── Directory.Build.props             # 统一版本、警告、NuGet 元数据
├── global.json                       # SDK 版本锁定
├── PCL.Server.sln
├── nuget.config                      # 私有源（如有）
└── README.md
```

---

## 4. 核心 PCL 源码迁移映射表（Phase 0 必读）

| PCL 源文件                          | 迁移目标                   | 关键类/方法                                                                                                                 | 迁移要点                                                                                      |
| ----------------------------------- | -------------------------- | --------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| `PCLCS/Minecraft/McVersion.cs`      | `Core/Models/McVersion.cs` | `NameToVersion`、`Drop`、`ModLoaders`、`OptiFineCode`                                                                       | 纯算法，去 VB 依赖，单测覆盖所有版本格式                                                      |
| `PCLCS/Minecraft/MCUtils.cs`        | `Core/Instance/MCUtils.cs` | `GetLibraries`、`ExtractNatives`、`FixAssets`                                                                               | `ZipArchive` 替代 `System.IO.Compression` 旧 API                                              |
| `Modules/Minecraft/ModDownload.vb`  | `Core/Download/*.cs`       | `NetFile`、`FileChecker`、`LoaderBase/Task/Combo`、`DlClientFix`、`DlClientList*`、`DlForge*`、`DlNeoForge*`、`DlOptiFine*` | **异步化**：`LoaderTask<TIn,TOut>` → `Task<TOut>` + `IProgress<double>` + `CancellationToken` |
| `Modules/Minecraft/ModLaunch.vb`    | `Core/Launch/*.cs`         | `McLaunchArgumentMain`、`McLaunchJava`、`McLaunchNatives`、`McLaunchRun`、`McLaunchMemoryOptimize`                          | 登录模块仅保留离线/微软账号；服务端不需要 Authlib/Nide                                        |
| `Modules/Minecraft/ModMinecraft.vb` | `Core/Instance/*.cs`       | `McInstance`、`McFolder`、`LoadJson`、`InheritChain`                                                                        | 文件锁 `McInstanceLock` → `FileLock`（跨平台）                                                |
| `Modules/Minecraft/ModModpack.vb`   | `Core/Modpack/*.cs`        | `ImportModpack`、`ExportModpack`                                                                                            | 支持 CurseForge/Modrinth/ATL/FTB 格式                                                         |

> **迁移原则**：
>
> 1. **只迁纯逻辑**，UI 相关代码（`Dispatcher`、`MyMsgBox`、`Hint`、`Ani*`）全丢弃。
> 2. **同步→异步**，所有网络/IO/压缩/解压加 `CancellationToken`。
> 3. **去 VB 运行时**：`Microsoft.VisualBasic` 命名空间全部替换为 `System`/`System.Linq`。
> 4. **配置外置**：`Settings.Get/Set` → `IOptions<AppSettings>` + `appsettings.json`。
> 5. **日志统一**：`Logger` → `Microsoft.Extensions.Logging.ILogger`。

---

## 5. 开发规范（强制）

### 5.1 Git / 提交规范

- **Trunk-based**：`main` 仅保护分支，功能分支 `feat/*`、`fix/*`、`refactor/*`。
- **Conventional Commits**：`feat(core): add Paper version resolver`、`fix(desktop): tray icon leak`。
- **PR 必须**：通过 CI（Build + Test + Lint）、至少 1 Review、无冲突。

### 5.2 代码风格

- **C#**：`dotnet format`（`.editorconfig` 统一）、`nullable: enable`、隐式 `using`、记录类型优先。
- **TypeScript**：`eslint` + `prettier` + `strict: true`，禁 `any`，组件用 `FC<Props>`。
- **XAML**：属性按 `x:Class` → `xmlns` → 布局 → 事件 → 样式顺序。

### 5.3 架构守则

| 规则                       | 说明                                                                              |
| -------------------------- | --------------------------------------------------------------------------------- |
| **Core 零依赖 UI**         | `PCL.Server.Core` 绝不引用 `Avalonia`/`AspNetCore`/`Microsoft.Extensions.Hosting` |
| **接口隔离外部 API**       | 每种服务端类型实现 `IServerTypeResolver`，单测 Mock `HttpMessageHandler`          |
| **进程管理仅在 Launch 层** | `ProcessManager` 只暴露 `StartAsync`/`StopAsync`/`OutputReceived`，不含业务逻辑   |
| **配置即代码**             | 启动参数模板、JVM 参数预设、备份 Cron 全部 JSON 可序列化                          |
| **单文件发布友好**         | 避免 `Assembly.LoadFrom`、插件目录扫描、Native Library P/Invoke（仅 Java）        |

---

## 6. 常用开发命令

```bash
# ---------- 初始化 ----------
dotnet restore
cd src/PCL.Server.WebUI && npm ci && cd ../..

# ---------- 日常开发 ----------
# 仅跑 Core 单测
dotnet test tests/PCL.Server.Core.Tests --no-build

# 启动 WebApi + WebUI（热重载）
# 终端 1
dotnet watch --project src/PCL.Server.WebApi run --urls "http://localhost:5000"
# 终端 2
cd src/PCL.Server.WebUI && npm run dev  # Vite proxy → :5000

# 启动桌面端（热重载需 Avalonia 11+）
dotnet watch --project src/PCL.Server.Desktop run

# ---------- 构建验证 ----------
# 全平台单文件
./deploy/packaging/build.sh   # 或 build.ps1
# 产物在 artifacts/<rid>/

# Docker 镜像
docker build -t pcl-server:local -f deploy/docker/Dockerfile .
docker compose -f deploy/docker/docker-compose.yml up -d

# ---------- 代码生成 ----------
# 从 WebApi 生成 TypeScript DTO（可选）
dotnet tool run swagger tofile --output src/PCL.Server.WebUI/src/types/api.d.ts \
  --format openapi3 --namespace PclServer.Api \
  src/PCL.Server.WebApi/bin/Debug/net8.0/PCL.Server.WebApi.dll
```

---

## 7. 关键领域模型（心中要有数）

```csharp
// Core/Models/ServerType.cs
public enum ServerType { Vanilla, Paper, Spigot, Fabric, Forge, NeoForge, Mohist, Purpur }

// Core/Models/InstanceConfig.cs
public record InstanceConfig(
    string Id,
    string Name,
    ServerType Type,
    string Version,           // 如 "1.20.4" / "1.20.1-47.1.99" / "26.1"
    JavaConfig Java,
    JvmArguments JvmArgs,
    ServerProperties Props,   // server.properties 强类型映射
    NetworkConfig Network,    // port, queryPort, rconPort
    BackupConfig Backup,      // cron, retention, paths[]
    AutoRestartConfig Restart,
    PluginModConfig Mods      // plugins[] / mods[] + 启用状态
);

// Core/ServerTypes/IServerTypeResolver.cs
public interface IServerTypeResolver {
    ServerType Type { get; }
    Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken ct);
    Task<DownloadInfo> GetDownloadAsync(ServerVersion version, CancellationToken ct);
    Task<LaunchArguments> BuildLaunchArgsAsync(InstanceConfig cfg, CancellationToken ct);
}

// Core/Launch/ProcessManager.cs
public interface IProcessManager {
    event Action<string> OutputReceived;   // 实时 stdout/stderr（含 ANSI）
    event Action<int> Exited;              // exit code
    Task<ProcessResult> StartAsync(LaunchArguments args, CancellationToken ct);
    Task StopAsync(TimeSpan gracefulTimeout, CancellationToken ct);
}
```

---

## 8. 阶段里程碑（对照执行）

| 阶段        | 周数 | 目标                   | 验收标准                                                     |
| ----------- | ---- | ---------------------- | ------------------------------------------------------------ |
| **Phase 0** | 1-2  | Core 库就绪            | 单测全绿、NuGet pack 可引用、零 UI 依赖                      |
| **Phase 1** | 2-3  | 7 类型 Resolver 全覆盖 | 每类型 `ListVersions`/`GetDownload`/`BuildLaunchArgs` 可跑通 |
| **Phase 2** | 3-4  | 实例管理 API 就绪      | CRUD、启停、WS 控制台、备份还原 E2E 通过                     |
| **Phase 3** | 4-6  | Avalonia 桌面 MVP      | 列表/向导/详情/控制台/托盘/自启 全可用                       |
| **Phase 4** | 5-7  | Web 端 MVP             | 仪表盘/实例/终端/文件管理/PWA/权限 全通                      |
| **Phase 5** | 7-8  | 多平台打包通过         | Win/Linux/macOS/ARM64 单文件 + Docker 均能跑通               |
| **Phase 6** | 8-10 | v1.0 发布              | 文档、安装向导、自动更新、遥测可选、CHANGELOG                |

---

## 9. 常见坑位预警（踩过就不用再踩）

| 坑位                                                   | 症状                                              | 规避方案                                                                                                 |
| ------------------------------------------------------ | ------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| `McVersion.NameToVersion` 对 26.x 版本解析错误         | Drop 序数算错、版本排序乱                         | 单测覆盖 `26.1`、`26.1-snapshot-1`、`1.20.4`、`1.12.2`、`16w01a`                                         |
| Forge/NeoForge 安装器需先运行再生成 server.jar         | 直接下载 universal/client.jar 无法启动            | Resolver 返回 `Installer` 步骤，`ProcessManager` 先跑安装器再启动                                        |
| PaperMC API 返回 `builds: [1,2,3...]` 需二次请求下载   | 只拿到版本号拿不到 JAR                            | `ListVersions` 返回含 `build` 字段，`GetDownload` 拼 `.../builds/{build}/downloads/...`                  |
| Avalonia 单文件发布丢失 `libSkiaSharp` / `libHarfBuzz` | Linux 上启动即崩                                  | `<PublishNativeLibraries>true</PublishNativeLibraries>` + `SelfContained=true`                           |
| SignalR WebSocket 在 nginx 后 400/404                  | 升级头未透传                                      | `proxy_http_version 1.1; proxy_set_header Upgrade $http_upgrade; proxy_set_header Connection "upgrade";` |
| xterm.js 粘贴大段文本卡死                              | `write` 阻塞 UI                                   | `terminal.write(text)` 分片 + `requestAnimationFrame`、或用 `addon-paste`                                |
| 备份时世界文件被占用导致复制失败                       | `IOException: The process cannot access the file` | 备份前发 `save-off` + `save-all flush`、等 `save-on` 再拷贝                                              |
| JVM 参数模板变量 `${heap}` `${gc}` 未替换              | 启动报错 `Unrecognized option`                    | `ArgumentBuilder` 做模板渲染，单测验证输出可被 `java` 解析                                               |

---

## 10. 新会话快速上手清单

1. `git pull && dotnet restore && cd src/PCL.Server.WebUI && npm ci`
2. 阅读 `docs/architecture.md` 理解模块边界
3. 跑通 `dotnet test tests/PCL.Server.Core.Tests` 确认环境
4. 看当前 Phase 进度（`TODO.md` 或 GitHub Projects）
5. 认领 Issue，建分支 `feat/xxx` 开干

---

## 11. 遥测与隐私（默认关闭）

- **仅收集**：启动次数、异常堆栈（脱敏）、服务端类型分布、.NET Runtime 版本。
- **不收集**：IP、用户名、世界数据、插件/模组列表、服务器地址。
- **开关**：`appsettings.json` → `Telemetry:Enabled: false`，UI 首次运行询问。

---

## 12. 许可证与致谢

- **代码许可**：MIT（参考 PCL 原仓库 `LICENCE`）
- **核心致谢**：
  - **Plain Craft Launcher 2 / PCL** — 核心逻辑来源
  - **BMCLAPI / PaperMC / FabricMC / NeoForged / Mohist / Purpur** — 版本元数据与下载源
  - **Avalonia / ASP.NET Core / React / xterm.js** — 框架支撑

---

> **记住**：Core 是灵魂，Desktop 与 Web 只是两层皮。  
> 任何时候 **Core 单测不过、接口未 Mock、配置硬编码** —— 直接拦住不让合。

