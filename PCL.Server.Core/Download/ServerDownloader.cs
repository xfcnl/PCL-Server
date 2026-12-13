using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Core.Download;

public interface IServerDownloader
{
    Task<InstallResult> DownloadAndInstallAsync(ServerType type, string mcVersion, string build, string targetDir,
        IProgress<double>? progress = null, CancellationToken cancellationToken = default, string java = "java");
}

public static class BuildSelection
{
    public static ServerVersion? SelectBuild(this IReadOnlyList<ServerVersion> versions, string? build)
    {
        var key = build?.Trim();
        if (string.IsNullOrEmpty(key) || key.Equals("latest", StringComparison.OrdinalIgnoreCase))
            return versions.FirstOrDefault(v => v.IsLatest);
        if (key.Equals("recommended", StringComparison.OrdinalIgnoreCase))
            return versions.FirstOrDefault(v => v.IsRecommended);
        return versions.FirstOrDefault(v => v.Build == key);
    }
}
