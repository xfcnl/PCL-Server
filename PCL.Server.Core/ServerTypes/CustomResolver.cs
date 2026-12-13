using Microsoft.Extensions.Logging;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Core.ServerTypes;

/// <summary>
/// 自定义服务器类型解析器（用于用户手动上传的 JAR）
/// </summary>
public class CustomResolver : BaseServerTypeResolver
{
    public override ServerType Type => ServerType.Custom;
    public override string DisplayName => "Custom";
    public override IReadOnlyList<string> SupportedMcVersions => Array.Empty<string>();

    public CustomResolver(HttpClient httpClient, ILogger<CustomResolver> logger)
        : base(httpClient, logger) { }

    public override Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        // 自定义类型不从 API 获取版本
        return Task.FromResult<IReadOnlyList<ServerVersion>>(Array.Empty<ServerVersion>());
    }

    public override Task<DownloadInfo> GetDownloadAsync(ServerVersion version, CancellationToken cancellationToken = default)
    {
        // 自定义类型不支持自动下载
        return Task.FromResult(new DownloadInfo("", ""));
    }


}