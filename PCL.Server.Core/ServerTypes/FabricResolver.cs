using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public sealed class FabricResolver(HttpClient client, ILogger<FabricResolver> logger) : BaseServerTypeResolver(client, logger)
{
    public override ServerType Type => ServerType.Fabric;
    private const string Api = "https://meta.fabricmc.net/v2/versions";
    public override async Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => (await Json(Api + "/game", ct)).Select(v => (string)v["version"]!).ToArray();

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        var url = $"{Api}/loader/{Segment(mcVersion)}";
        var loaders = await Json(url, cancellationToken);
        if (!loaders.Any()) return [];
        var installers = await Json(Api + "/installer", cancellationToken);
        var installer = (string?)installers.OrderByDescending(i => (bool?)i["stable"] == true).FirstOrDefault()?["version"];
        if (installer == null) return [];
        return Latest(loaders.Select(row => row["loader"]!).Select(loader =>
        {
            var version = (string)loader["version"]!;
            return new ServerVersion(mcVersion, version, $"Fabric {mcVersion} ({version})",
                $"{url}/{Segment(version)}/{Segment(installer)}/server/jar", IsRecommended: (bool?)loader["stable"] == true,
                Metadata: new() { ["installer"] = installer, ["loader"] = version });
        }));
    }
}
