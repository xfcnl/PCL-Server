using System.ComponentModel;
using System.Text;
using ModelContextProtocol.Server;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Mcp.Tools;

[McpServerToolType]
public sealed class DownloadTools(McpRuntime runtime)
{
    [McpServerTool(Name = "list_mc_versions"), Description("查询某服务端类型支持的 Minecraft 版本（在线，失败时回退本地列表）。")]
    public async Task<string> ListMcVersions(
        [Description("服务端类型，如 Paper / Vanilla / Forge / Fabric / NeoForge / Purpur / Folia / Spigot / Mohist / Sponge")] string type,
        CancellationToken ct = default)
    {
        if (!TryParseType(type, out var serverType, out var error)) return error;
        var resolver = runtime.Resolvers.GetResolver(serverType);
        IReadOnlyList<string> versions;
        string source;
        try { versions = await resolver.ListMcVersionsAsync(ct); source = "在线"; }
        catch (Exception ex)
        {
            versions = ServerTypes.GetMetadata(serverType).SupportedMcVersions;
            source = $"本地（在线查询失败：{ex.Message}）";
        }
        var releases = versions.Where(v => v.All(c => char.IsDigit(c) || c == '.')).Take(30).ToList();
        var sb = new StringBuilder($"{serverType} 支持 {versions.Count} 个版本（{source}）。最新正式版：\n");
        foreach (var v in releases) sb.AppendLine($"- {v}");
        return sb.ToString();
    }

    [McpServerTool(Name = "list_builds"), Description("查询指定 MC 版本下某服务端类型的可用构建，判断该组合是否受支持。")]
    public async Task<string> ListBuilds(
        [Description("服务端类型，如 Paper")] string type,
        [Description("Minecraft 版本，如 1.20.4")] string mcVersion,
        CancellationToken ct = default)
    {
        if (!TryParseType(type, out var serverType, out var error)) return error;
        try
        {
            var versions = await runtime.Resolvers.GetResolver(serverType).ListVersionsAsync(mcVersion, ct);
            if (versions.Count == 0) return $"{serverType} 不支持 MC {mcVersion}（没有可用构建）。";
            var sb = new StringBuilder($"{serverType} 在 MC {mcVersion} 下有 {versions.Count} 个构建，最新 5 个：\n");
            foreach (var v in versions.Take(5))
                sb.AppendLine($"- 构建 {v.Build}: {v.DisplayName}{(v.IsRecommended ? " [推荐]" : "")}");
            return sb.AppendLine("创建时 build 可填 \"latest\" 自动选最新。").ToString();
        }
        catch (Exception ex) { return $"查询失败：{ex.Message}"; }
    }

    [McpServerTool(Name = "create_server"), Description("下载并创建新的服务器实例（耗时数分钟，含安装器执行）。自动按设备内存配置 JVM。目标目录必须为空。创建后需用 start_server 启动并同意 EULA。")]
    public async Task<string> CreateServer(
        [Description("服务器名称（作为子目录名）")] string name,
        [Description("服务端类型，如 Paper")] string type,
        [Description("Minecraft 版本，如 1.20.4")] string mcVersion,
        [Description("安装根目录，服务器将创建在 <directory>/<name>；留空使用默认实例目录")] string directory = "",
        [Description("构建号，默认 latest")] string build = "latest",
        [Description("Java 可执行路径，默认 auto 使用 PATH")] string javaPath = "auto",
        CancellationToken ct = default)
    {
        if (string.IsNullOrWhiteSpace(name) || name is "." or ".." || name.IndexOfAny(Path.GetInvalidFileNameChars()) >= 0)
            return "名称无效：不能为空、含路径非法字符或为 . / ..";
        if (!TryParseType(type, out var serverType, out var error)) return error;
        if (await runtime.FindAsync(name, ct) != null) return $"已存在同名实例「{name}」，请换个名称。";

        var root = string.IsNullOrWhiteSpace(directory)
            ? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "PCL.Server", "servers")
            : directory;
        var serverDir = Path.GetFullPath(Path.Combine(root, name));
        if (Directory.Exists(serverDir) && Directory.EnumerateFileSystemEntries(serverDir).Any())
            return $"目标目录非空：{serverDir}，请选择其他名称或目录。";
        Directory.CreateDirectory(serverDir);

        try
        {
            var installed = await runtime.CreateDownloader().DownloadAndInstallAsync(
                serverType, mcVersion, build, serverDir, java: javaPath, cancellationToken: ct);
            if (!installed.Success) return $"下载或安装失败：{installed.ErrorMessage}";

            var (min, max) = ComputeDefaultMemory(serverType);
            var jvmArgs = "-XX:+UseG1GC -XX:+ParallelRefProcEnabled -XX:MaxGCPauseMillis=200"
                + (serverType is ServerType.Forge or ServerType.NeoForge or ServerType.Mohist ? " -XX:+UnlockExperimentalVMOptions" : "");
            var config = new ServerInstanceConfig(Guid.NewGuid().ToString("N"), name, serverType, mcVersion, build,
                max, min, jvmArgs, javaPath, serverDir, new(), new(), new(), new());
            await runtime.Store.AddAsync(config, ct);
            return $"创建成功！\n{runtime.Describe(config)}\n服务端 JAR：{installed.ServerJarPath}\n下一步：start_server 启动（需同意 EULA）。";
        }
        catch (Exception ex) { return $"创建失败：{ex.Message}\n目录：{serverDir}（可手动清理后重试）"; }
    }

    private static (int min, int max) ComputeDefaultMemory(ServerType type)
    {
        var availableMb = (int)(GC.GetGCMemoryInfo().TotalAvailableMemoryBytes / 1024 / 1024);
        var recommended = type switch
        {
            ServerType.Vanilla or ServerType.Fabric => Math.Min(availableMb / 3, 2048),
            ServerType.Paper or ServerType.Purpur or ServerType.Folia => Math.Min(availableMb / 3, 4096),
            ServerType.Spigot => Math.Min(availableMb / 3, 3072),
            ServerType.Forge or ServerType.NeoForge => Math.Min(availableMb / 2, 6144),
            ServerType.Mohist => Math.Min(availableMb / 2, 5120),
            _ => Math.Min(availableMb / 3, 2048)
        };
        var min = Math.Max(512, recommended / 4);
        var max = Math.Max(min, recommended);
        return (Math.Min(min, Math.Max(512, availableMb - 512)), Math.Min(max, Math.Max(512, availableMb - 256)));
    }

    internal static bool TryParseType(string input, out ServerType type, out string error)
    {
        if (Enum.TryParse(input, ignoreCase: true, out type) && type != ServerType.Custom && Enum.IsDefined(type))
        {
            error = "";
            return true;
        }
        type = default;
        error = $"未知服务端类型「{input}」。可选：{string.Join(" / ", Enum.GetValues<ServerType>().Where(t => t != ServerType.Custom))}";
        return false;
    }
}
