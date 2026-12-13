# 服务端解析与安装（Phase 1）

`AddPCLServerCore()` 注册 `IServerTypeResolverFactory`、`IServerDownloader` 和名为 `ServerTypeResolver` 的 HttpClient。测试可替换该客户端的主处理器，无需访问公网。

```csharp
var resolver = services.GetRequiredService<IServerTypeResolverFactory>().GetResolver(ServerType.Paper);
var matrix = await resolver.ListMcVersionsAsync(ct);
var builds = await resolver.ListVersionsAsync("1.20.4", ct);
var downloader = services.GetRequiredService<IServerDownloader>();
var result = await downloader.DownloadAndInstallAsync(
    resolver.Type, "1.20.4", "latest", instanceDir, cancellationToken: ct, java: "java");
if (!result.Success) throw new InvalidOperationException(result.ErrorMessage);
var launch = await resolver.BuildLaunchArgsAsync(result.ServerJarPath, config, ct);
```

`latest`、`recommended` 和具体构建号使用不同的选择条件；没有匹配时不应擅自安装其他构建。动态版本列表以 `ListMcVersionsAsync` 为准，静态元数据仅供展示。

| 类型 | 来源和安装方式 |
| --- | --- |
| Vanilla | Mojang manifest v2，区分 client/server，保留 assets 索引元数据 |
| Paper / Folia | PaperMC Fill v3，选择 `server:default` |
| Spigot | Paper 版本作为候选，Spigot revision 校验；需要 JDK 和 Git 执行 BuildTools |
| Fabric | Fabric Meta loader + installer 生成服务端 JAR URL |
| Forge | BMCLAPI 构建列表、Forge Maven 安装器，包含部分 PCL 旧版分支修正 |
| NeoForge | NeoForged Maven，区分 1.20.1 旧坐标和新坐标 |
| Mohist / Purpur | 各项目 API，按构建号下载 |

Sponge、Custom 是扩展类型，不属于上述验收范围。Custom 不提供自动下载。

普通服务端保存为 `server.jar`。安装器类型需使用安装结果，`.pcl-entry` 保存相对入口，可能是 `libraries` 下的 `win_args.txt` 或 `unix_args.txt`。启动时将 `JvmArgs`、`ProgramArgs` 依次追加到 `ProcessStartInfo.ArgumentList`，不要重复添加 `-jar`。首次启动前由管理员自行阅读并接受 Minecraft EULA。

## Web 路由

- `GET /api/server-types`、`GET /api/server-types/{type}`：类型及静态元数据。
- `GET /api/server-types/{type}/versions`：上游 MC 版本列表。
- `GET /api/server-types/{type}/versions/{mcVersion}`：构建列表。
- `GET /api/server-types/{type}/versions/{mcVersion}/builds/{build}/download`：下载元数据。
- `POST /api/server-types/{type}/launch-args`：普通 JAR 参数预览。
- 下载和安装统一通过 `POST /api/servers` 创建实例，不再使用独立的 `server-types/install` 或 `server-types/download` POST 接口。

## 验证

使用 .NET 8 SDK 执行 `dotnet test PCL.Server.Tests --filter FullyQualifiedName~ServerTypeResolverTests`。模拟响应测试不验证上游实时可用性，也不执行 Java 安装器；仍需在独立的测试目录验证实际安装和启动。
