using PCL.Server.Core.Minecraft;
using PCL.Server.Core.Launch;

namespace PCL.Server.Core.ServerTypes;

public sealed class ForgeResolver(HttpClient client, ILogger<ForgeResolver> logger) : InstallerResolver(client, logger)
{
    public override ServerType Type => ServerType.Forge;
    private const string Api = "https://bmclapi2.bangbang93.com/forge/minecraft";
    public override async Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default)
        => (await Json(Api, ct)).Select(v => v.ToString().Replace('_', '-')).ToArray();

    public override async Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default)
    {
        var mc = Segment(mcVersion.Replace('-', '_'));
        var rows = await Json($"{Api}/{mc}", cancellationToken);
        var result = new List<ServerVersion>();
        foreach (var row in rows)
        {
            var installer = row["files"]?.FirstOrDefault(f => (string?)f["category"] == "installer" && (string?)f["format"] == "jar");
            if (installer == null) continue;
            var hash = (string?)installer["hash"];
            var version = (string)row["version"]!;
            if (!Version.TryParse(version, out var parsed)) continue;
            var branch = (string?)row["branch"];
            // ModDownload.vb: DlForgeVersionEntry 的历史分支修正。
            if (version is "11.15.1.2318" or "11.15.1.1902" or "11.15.1.1890") branch = "1.8.9";
            if (mc == "1.7.10" && parsed.Revision >= 1300) branch ??= mc;
            var coordinate = $"{mc}-{version}" + (string.IsNullOrWhiteSpace(branch) ? "" : $"-{Segment(branch)}");
            var url = $"https://maven.minecraftforge.net/net/minecraftforge/forge/{coordinate}/forge-{coordinate}-installer.jar";
            result.Add(new(mcVersion, version, $"Forge {coordinate}", url, (DateTime?)row["modified"], (bool?)row["recommended"] == true,
                Sha256: hash?.Length == 64 ? hash : null, Sha1: hash?.Length == 40 ? hash : null));
        }
        return Latest(result.OrderByDescending(v => Version.Parse(v.Build)));
    }
}

public abstract class InstallerResolver(HttpClient client, ILogger logger) : BaseServerTypeResolver(client, logger)
{
    public override bool RequiresInstallation => true;
    public override Task<InstallResult> InstallAsync(string installerPath, string targetDir, string mcVersion, CancellationToken ct = default, string java = "java")
        => InstallerRunner.RunAsync(Type, java, installerPath, targetDir, mcVersion, ct);
}
