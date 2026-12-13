using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public abstract class BaseServerTypeResolver(HttpClient client, ILogger logger) : IServerTypeResolver
{
    protected ILogger Logger => logger;
    public abstract ServerType Type { get; }
    public virtual string DisplayName => Type.ToString();
    public virtual IReadOnlyList<string> SupportedMcVersions => Minecraft.ServerTypes.GetMetadata(Type).SupportedMcVersions;
    public virtual Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => Task.FromResult(SupportedMcVersions);
    public abstract Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default);
    public virtual bool RequiresInstallation => false;
    public virtual Task<InstallResult> InstallAsync(string installerPath, string targetDir, string mcVersion, CancellationToken ct = default, string java = "java")
        => throw new NotSupportedException("此类型不需要安装器");

    protected Task<string> GetStringAsync(string url, CancellationToken ct) => client.GetStringAsync(url, ct);
    protected async Task<JToken> Json(string url, CancellationToken ct) => JToken.Parse(await GetStringAsync(url, ct));
    protected static string Segment(string value) => Regex.IsMatch(value, @"\A[a-zA-Z0-9][a-zA-Z0-9_.+\-]*\z")
        ? Uri.EscapeDataString(value) : throw new ArgumentException("无效版本号", nameof(value));

    protected static IReadOnlyList<ServerVersion> Latest(IEnumerable<ServerVersion> sorted)
    {
        var items = sorted.ToArray();
        if (items.Length > 0) items[0] = items[0] with { IsLatest = true };
        return items;
    }

    public virtual Task<DownloadInfo> GetDownloadAsync(ServerVersion version, CancellationToken cancellationToken = default)
    {
        cancellationToken.ThrowIfCancellationRequested();
        if (!Uri.TryCreate(version.DownloadUrl, UriKind.Absolute, out var uri) || uri.Scheme != Uri.UriSchemeHttps)
            throw new InvalidDataException("缺少有效的 HTTPS 下载地址");
        var name = Type == ServerType.Spigot ? "BuildTools.jar" :
            $"{Type.ToString().ToLowerInvariant()}-{Segment(version.Version)}-{Segment(version.Build)}{(RequiresInstallation ? "-installer" : "")}.jar";
        return Task.FromResult(new DownloadInfo(version.DownloadUrl, name, version.Size, version.Sha256, Sha1: version.Sha1));
    }

    public virtual Task<LaunchArguments> BuildLaunchArgsAsync(string serverJarPath, ServerInstanceConfig config, CancellationToken cancellationToken = default)
    {
        cancellationToken.ThrowIfCancellationRequested();
        var args = new List<string> { $"-Xmx{config.MaxMemory}M", $"-Xms{config.MinMemory}M" };
        foreach (Match m in Regex.Matches(config.JvmArgs, "(?:[^\\s\"]|\"[^\"]*\")+"))
            args.Add(m.Value.Replace("\"", ""));
        if (serverJarPath.EndsWith("_args.txt", StringComparison.OrdinalIgnoreCase))
            args.Add("@" + serverJarPath);
        else
            args.AddRange(["-jar", serverJarPath]);
        return Task.FromResult(new LaunchArguments("", args, ["nogui"], new Dictionary<string, string>(), config.Directory));
    }
}
