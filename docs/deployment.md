# 发布与部署（待实机验证）

在仓库根目录使用 .NET 8 SDK 和 Bash（Windows 可用 Git Bash）：

```bash
dotnet test PCL.Server.Tests -c Release
bash deploy/packaging/build.sh linux-x64 win-x64
```

省略参数会尝试发布 win、linux、osx 的 x64 和 arm64 六种 RID。输出在 `artifacts/<rid>/Desktop` 与 `artifacts/<rid>/Web`。每次发布会替换对应输出目录，运行数据请放在其他目录。进入输出目录执行 `sha256sum -c SHA256SUMS`（macOS 用 `shasum -a 256 -c SHA256SUMS`）。

程序使用自包含单文件模式，未启用裁剪；Web 的 `wwwroot` 必须随目录分发。自包含不包括 Java，需另装匹配 MC 版本的 JRE。macOS 包未签名或公证。

## Linux 本地运行 Web

```bash
cd artifacts/linux-x64/Web
export PCL_BASE_PATH="$HOME/.local/share/pcl-server"
./PCL.Server.Web --urls http://127.0.0.1:8080
```

## Docker Compose

在仓库根目录执行，先确保 `./data` 和 `./logs` 对镜像内的 `app` 用户可写（默认 UID 1654）。升级已有部署时先备份这两个目录，检查原用户权限。

```bash
docker compose config
docker compose up -d --build
curl -f http://127.0.0.1:8080/health
docker compose logs -f pcl-server
```

镜像使用 Java 21，不适用于需要更高版本的服务端。健康检查只确认面板响应，不代表游戏实例已经就绪。Compose 默认仅在本机发布面板端口，游戏端口 25565 独立映射。管理 API 尚未完成认证授权，不要将面板开放到公网。

Web 实例索引为 `$PCL_BASE_PATH/servers_config.json`，新实例存放在其同级 `servers/<id>`。桌面端使用当前用户 LocalApplicationData 下的 `PCL.Server/desktop-servers.json`，两端索引不自动同步。
