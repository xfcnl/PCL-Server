using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public sealed class MohistResolver(HttpClient client, ILogger<MohistResolver> logger) : BaseServerTypeResolver(client, logger)
{
    public override ServerType Type => ServerType.Mohist;
    private const string Api = "https://api.mohistmc.com/project/mohist";
    public override async Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => (await Json(Api + "/versions", ct)).Select(v => (string)v["name"]!).ToArray();

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        var url = $"{Api}/{Segment(mcVersion)}/builds";
        return Latest((await Json(url, cancellationToken)).OrderByDescending(b => (int)b["id"]!).Select(b =>
        {
            var id = (int)b["id"]!;
            return new ServerVersion(mcVersion, id.ToString(), $"Mohist {mcVersion} #{id}", $"{url}/{id}/download",
                (DateTime?)b["build_date"], Sha256: (string?)b["file_sha256"]);
        }));
    }
}
