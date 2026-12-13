using System.Text.Json;
using Microsoft.Extensions.Logging;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Core.ServerTypes;

/// <summary>
/// Sponge 服务器类型解析器
/// </summary>
public class SpongeResolver : BaseServerTypeResolver
{
    private const string RepoBaseUrl = "https://repo.spongepowered.org/maven/org/spongepowered";

    public override ServerType Type => ServerType.Sponge;
    public override string DisplayName => "Sponge";
    public override IReadOnlyList<string> SupportedMcVersions => McVersions;

    private static readonly string[] McVersions =
    [
        "1.16.5", "1.16.4", "1.16.3", "1.16.2", "1.16.1",
        "1.12.2"
    ];

    public SpongeResolver(HttpClient httpClient, ILogger<SpongeResolver> logger)
        : base(httpClient, logger) { }

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        // Sponge 有两个主要版本: Vanilla (基于 Forge) 和 Common (基于 Bukkit)
        // 这里主要提供 Forge 版本的 Sponge
        string apiUrl = $"{RepoBaseUrl}/spongevanilla/maven-metadata.xml";
        string xml = await GetStringAsync(apiUrl, cancellationToken);
        if (string.IsNullOrEmpty(xml))
            return Array.Empty<ServerVersion>();

        // 解析 maven-metadata.xml 获取版本列表
        var result = new List<ServerVersion>();

        try
        {
            using var stringReader = new StringReader(xml);
            using var xmlReader = System.Xml.XmlReader.Create(stringReader);
            var doc = System.Xml.Linq.XDocument.Load(xmlReader);
            
            var versions = doc.Descendants("version")
                .Where(v => v.Value.Contains(mcVersion))
                .Select(v => v.Value)
                .Distinct()
                .OrderByDescending(v => v)
                .Take(10); // 只取最新 10 个版本

            foreach (var version in versions)
            {
                string downloadUrl = $"{RepoBaseUrl}/spongevanilla/{version}/spongevanilla-{version}.jar";
                result.Add(new ServerVersion(
                    Version: mcVersion,
                    Build: version,
                    DisplayName: $"SpongeVanilla {version}",
                    DownloadUrl: downloadUrl,
                    IsRecommended: false,
                    IsLatest: result.Count == 0,
                    Metadata: new Dictionary<string, string>
                    {
                        ["type"] = "vanilla",
                        ["full_version"] = version
                    }));
            }
        }
        catch (Exception ex)
        {
            Logger.LogError(ex, "解析 Sponge 版本元数据失败");
        }

        // 也添加 SpongeForge
        apiUrl = $"{RepoBaseUrl}/spongeforge/maven-metadata.xml";
        xml = await GetStringAsync(apiUrl, cancellationToken);
        if (!string.IsNullOrEmpty(xml))
        {
            try
            {
                using var stringReader = new StringReader(xml);
                using var xmlReader = System.Xml.XmlReader.Create(stringReader);
                var doc = System.Xml.Linq.XDocument.Load(xmlReader);
                
                var versions = doc.Descendants("version")
                    .Where(v => v.Value.Contains(mcVersion))
                    .Select(v => v.Value)
                    .Distinct()
                    .OrderByDescending(v => v)
                    .Take(10);

                foreach (var version in versions)
                {
                    string downloadUrl = $"{RepoBaseUrl}/spongeforge/{version}/spongeforge-{version}.jar";
                    result.Add(new ServerVersion(
                        Version: mcVersion,
                        Build: version,
                        DisplayName: $"SpongeForge {version}",
                        DownloadUrl: downloadUrl,
                        IsRecommended: false,
                        IsLatest: false,
                        Metadata: new Dictionary<string, string>
                        {
                            ["type"] = "forge",
                            ["full_version"] = version
                        }));
                }
            }
            catch (Exception ex)
            {
                Logger.LogError(ex, "解析 SpongeForge 版本元数据失败");
            }
        }

        return result;
    }

    public override async Task<DownloadInfo> GetDownloadAsync(ServerVersion version, CancellationToken cancellationToken = default)
    {
        return new DownloadInfo(
            DownloadUrl: version.DownloadUrl,
            FileName: $"sponge-{version.Build}.jar",
            FileSize: null,
            Sha256: null);
    }


}