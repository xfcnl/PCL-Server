using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public sealed class VanillaResolver(HttpClient client, ILogger<VanillaResolver> logger) : BaseServerTypeResolver(client, logger)
{
    public override ServerType Type => ServerType.Vanilla;
    private const string Manifest = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json";
    public override async Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => (await Json(Manifest, ct))["versions"]!.Select(v => (string)v["id"]!).ToArray();

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        var entry = (await Json(Manifest, cancellationToken))["versions"]!.FirstOrDefault(v => (string?)v["id"] == mcVersion);
        if (entry == null) return [];
        var data = await Json((string)entry["url"]!, cancellationToken);
        var server = data["downloads"]?["server"];
        if (server?["url"] == null) return [];
        var metadata = new Dictionary<string, string>();
        if (data["downloads"]?["client"]?["url"] is { } clientUrl) metadata["clientUrl"] = clientUrl.ToString();
        if (data["assetIndex"] is JObject index)
        {
            metadata["assetIndex"] = index.ToString(Formatting.None);
            metadata["assetIndexId"] = (string?)index["id"] ?? "";
        }
        return [new(mcVersion, "latest", $"Vanilla {mcVersion}", (string)server["url"]!,
            (DateTime?)data["releaseTime"], (string?)data["type"] == "release", true, Metadata: metadata,
            Size: (long?)server["size"], Sha1: (string?)server["sha1"])];
    }
}
