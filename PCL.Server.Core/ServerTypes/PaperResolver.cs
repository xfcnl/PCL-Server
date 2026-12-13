using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public sealed class PaperResolver(HttpClient client, ILogger<PaperResolver> logger)
    : PaperProjectResolver(client, logger, ServerType.Paper);

public abstract class PaperProjectResolver(HttpClient client, ILogger logger, ServerType project)
    : BaseServerTypeResolver(client, logger)
{
    public override ServerType Type => project;
    private string Api => $"https://fill.papermc.io/v3/projects/{Type.ToString().ToLowerInvariant()}";
    public override async Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => (await Json(Api, ct))["versions"]!.Children<JProperty>().SelectMany(p => p.Value).Select(v => v.ToString()).ToArray();

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        var builds = await Json($"{Api}/versions/{Segment(mcVersion)}/builds", cancellationToken);
        var result = new List<ServerVersion>();
        foreach (var build in builds.OrderByDescending(b => (int)b["id"]!))
        {
            var file = build["downloads"]?["server:default"];
            if (file?["url"] == null) continue;
            var id = build["id"]!.ToString();
            result.Add(new(mcVersion, id, $"{Type} {mcVersion} #{id}", (string)file["url"]!,
                (DateTime?)build["time"], (string?)build["channel"] == "STABLE", Size: (long?)file["size"],
                Sha256: (string?)file["checksums"]?["sha256"]));
        }
        return Latest(result);
    }
}
