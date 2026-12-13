using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public sealed class NeoForgeResolver(HttpClient client, ILogger<NeoForgeResolver> logger) : InstallerResolver(client, logger)
{
    public override ServerType Type => ServerType.NeoForge;
    private const string Maven = "https://maven.neoforged.net";
    private async Task<JToken> Versions(string package, CancellationToken ct)
        => (await Json($"{Maven}/api/maven/versions/releases/net/neoforged/{package}", ct))["versions"]!;

    // 对应 PCL DlNeoForgeListEntry：legacy、愚人节快照、旧版及 26.x 坐标。
    private static (string Mc, Version Number)? Parse(string id)
    {
        if (id.StartsWith("1.20.1-") && Version.TryParse(id[7..], out var legacy)) return ("1.20.1", legacy);
        var core = id.Split('-', '+')[0];
        var parts = core.Split('.');
        if (parts.Length == 3 && parts[0] == "0" && int.TryParse(parts[2], out int n)) return (parts[1], new Version(0, 0, n));
        if (!Version.TryParse(core, out var version) || version.Build < 0) return null;
        var mc = version.Major >= 24 ? version.ToString(3) : $"1.{version.Major}.{version.Minor}";
        if (mc.EndsWith(".0")) mc = mc[..^2];
        if (id.IndexOf('+') is int plus && plus >= 0) mc += "-" + id[(plus + 1)..];
        return (mc, version);
    }

    public override async Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => (await Versions("neoforge", ct)).Select(v => Parse(v.ToString())?.Mc).OfType<string>().Append("1.20.1").Distinct().ToArray();

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        var package = mcVersion == "1.20.1" ? "forge" : "neoforge";
        var ids = await Versions(package, cancellationToken);
        return Latest(from token in ids
                      let id = token.ToString()
                      let parsed = Parse(id)
                      where parsed?.Mc == mcVersion
                      orderby parsed?.Number descending, id.Contains('-') ascending
                      let root = $"{Maven}/releases/net/neoforged/{package}/{Segment(id)}"
                      select new ServerVersion(mcVersion, package == "forge" ? id[7..] : id, $"NeoForge {id}",
                          $"{root}/{package}-{Segment(id)}-installer.jar", IsRecommended: !id.Contains("alpha") && !id.Contains("beta")));
    }
}
