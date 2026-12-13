using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public sealed class PurpurResolver(HttpClient client, ILogger<PurpurResolver> logger) : BaseServerTypeResolver(client, logger)
{
    public override ServerType Type => ServerType.Purpur;
    private const string Api = "https://api.purpurmc.org/v2/purpur";
    public override async Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => (await Json(Api, ct))["versions"]!.Select(v => v.ToString()).ToArray();

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        var url = $"{Api}/{Segment(mcVersion)}";
        var builds = (await Json(url, cancellationToken))["builds"]!;
        return Latest(builds["all"]!.Select(b => (int)b).OrderDescending().Select(id =>
            new ServerVersion(mcVersion, id.ToString(), $"Purpur {mcVersion} #{id}", $"{url}/{id}/download",
                IsRecommended: id == (int?)builds["latest"])));
    }
}
