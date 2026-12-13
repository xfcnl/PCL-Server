using PCL.Server.Core.Java;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Core.Launch;

/// <summary>将安装器记录的入口和服务端版本参数转换成进程请求，进程层不解析 MC 配置。</summary>
public sealed class ServerLauncher(IServerTypeResolverFactory resolvers, JavaManager java, IProcessManager processes)
{
    public string ResolveJava(string path)
    {
        if (string.IsNullOrWhiteSpace(path) || path is "auto" or "java") return "java";
        var installation = java.JavaList.FirstOrDefault(j => j.Path == path || j.ExecutablePath == path);
        if (installation != null) return installation.ExecutablePath;
        // 桌面端可保存完整可执行路径，Java 扫描尚未结束时也能恢复。
        if (Path.IsPathFullyQualified(path) && File.Exists(path) &&
            Path.GetFileName(path).Equals(OperatingSystem.IsWindows() ? "java.exe" : "java", StringComparison.OrdinalIgnoreCase))
            return path;
        throw new InvalidOperationException("未找到指定 Java");
    }

    public async Task<ProcessResult> StartAsync(ServerInstanceConfig config, CancellationToken ct = default)
    {
        var root = Path.GetFullPath(config.Directory);
        var marker = Path.Combine(root, ".pcl-entry");
        var entry = File.Exists(marker) ? (await File.ReadAllTextAsync(marker, ct).ConfigureAwait(false)).Trim() : "server.jar";
        if (string.IsNullOrWhiteSpace(entry) || Path.IsPathRooted(entry) || entry.Replace('\\', '/').Split('/').Contains(".."))
            throw new InvalidDataException("无效的服务端入口");
        if (!File.Exists(Path.Combine(root, entry))) throw new FileNotFoundException("服务器入口不存在", entry);
        var args = await resolvers.GetResolver(config.Type).BuildLaunchArgsAsync(entry, config with { Directory = root }, ct)
            .ConfigureAwait(false);
        var request = new ProcessRequest(config.Id, ResolveJava(config.JavaPath), args.WorkingDirectory,
            args.JvmArgs.Concat(args.ProgramArgs).ToArray(), args.EnvironmentVariables);
        return await processes.StartAsync(request, ct).ConfigureAwait(false);
    }
}
