using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public sealed class SpigotResolver(HttpClient client, ILogger<SpigotResolver> logger) : InstallerResolver(client, logger)
{
    public override ServerType Type => ServerType.Spigot;
    private const string Tools = "https://hub.spigotmc.org/jenkins/job/BuildTools/lastSuccessfulBuild/artifact/target/BuildTools.jar";
    public override async Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => (await Json("https://fill.papermc.io/v3/projects/paper", ct))["versions"]!.Children<JProperty>()
            .SelectMany(p => p.Value).Select(v => v.ToString()).Where(v => Version.TryParse(v, out _)).ToArray();

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        // Paper 仅供候选列表；实际支持的 revision 由 Spigot 判定。
        try
        {
            var info = await Json($"https://hub.spigotmc.org/versions/{Segment(mcVersion)}.json", cancellationToken);
            if (info["refs"]?["Spigot"] == null) return [];
            return [new(mcVersion, "latest", $"Spigot {mcVersion} (BuildTools)", Tools, IsLatest: true)];
        }
        catch (HttpRequestException ex) when (ex.StatusCode == HttpStatusCode.NotFound) { return []; }
    }
}
