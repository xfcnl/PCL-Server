using System.Security.Cryptography;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Core.Download;

public sealed class ServerDownloaderV2(IServerTypeResolverFactory factory, IHttpClientFactory clients) : IServerDownloader
{
    public async Task<InstallResult> DownloadAndInstallAsync(ServerType type, string mcVersion, string build, string targetDir,
        IProgress<double>? progress = null, CancellationToken cancellationToken = default, string java = "java")
    {
        var resolver = factory.GetResolver(type);
        var version = (await resolver.ListVersionsAsync(mcVersion, cancellationToken)).SelectBuild(build);
        if (version == null) return new(false, "", $"未找到构建: {mcVersion} / {build}");
        var download = await resolver.GetDownloadAsync(version, cancellationToken);
        cancellationToken.ThrowIfCancellationRequested();
        using var instanceLock = InstanceLock.Acquire(targetDir);
        var path = Path.Combine(Path.GetFullPath(targetDir), resolver.RequiresInstallation ? Path.GetFileName(download.FileName) : "server.jar");
        await DownloadAsync(download, path, progress, cancellationToken);
        var result = resolver.RequiresInstallation
            ? await resolver.InstallAsync(path, targetDir, mcVersion, cancellationToken, java)
            : new InstallResult(true, path);
        if (result.Success)
            await File.WriteAllTextAsync(Path.Combine(targetDir, ".pcl-entry"), Path.GetRelativePath(targetDir, result.ServerJarPath), cancellationToken);
        return result;
    }

    private async Task DownloadAsync(DownloadInfo download, string path, IProgress<double>? progress, CancellationToken ct)
    {
        using var client = clients.CreateClient(ServerTypeResolverFactory.ClientName);
        var expected = download.Sha256 ?? download.Sha1;
        var temp = path + "." + Guid.NewGuid().ToString("N") + ".part";
        try
        {
            long count = await SegmentedDownload.SaveAsync(client,
                () => new HttpRequestMessage(HttpMethod.Get, download.DownloadUrl), temp,
                download.FileSize, expected != null, progress == null ? null : progress.Report, ct);
            if (count == 0 || download.FileSize is long size && count != size)
                throw new InvalidDataException("下载大小不符");
            if (expected != null)
            {
                await using var input = File.OpenRead(temp);
                var hash = download.Sha256 != null ? await SHA256.HashDataAsync(input, ct) : await SHA1.HashDataAsync(input, ct);
                if (!expected.Equals(Convert.ToHexString(hash), StringComparison.OrdinalIgnoreCase))
                    throw new InvalidDataException("下载哈希不符");
            }
            ct.ThrowIfCancellationRequested();
            File.Move(temp, path, true);
        }
        finally { File.Delete(temp); }
    }
}
