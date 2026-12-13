using System.Net;
using Microsoft.Extensions.DependencyInjection;
using PCL.Server.Core;
using PCL.Server.Core.Download;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;
using Xunit;

namespace PCL.Server.Tests;

public sealed class ServerTypeResolverTests : IDisposable
{
    private sealed class Handler : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken ct)
        {
            ct.ThrowIfCancellationRequested();
            Assert.Contains("PCL-Server", request.Headers.UserAgent.ToString());
            var body = request.RequestUri!.AbsolutePath switch
            {
                "/mc/game/version_manifest_v2.json" => """{"versions":[{"id":"1.20.4","url":"https://example.org/meta"}]}""",
                "/meta" => """{"downloads":{"client":{"url":"https://example.org/client"},"server":{"url":"https://example.org/server"}},"assetIndex":{"id":"12"}}""",
                "/v3/projects/paper" => """{"versions":{"1.20":["1.20.4","1.20.1"]}}""",
                "/v3/projects/paper/versions/1.20.4/builds" => """[{"id":499,"channel":"STABLE","downloads":{"server:default":{"url":"https://example.org/paper.jar"}}}]""",
                "/versions/1.20.4.json" => """{"refs":{"Spigot":"abcd"}}""",
                "/v2/versions/loader/1.20.4" => """[{"loader":{"version":"0.16.1","stable":true}}]""",
                "/v2/versions/installer" => """[{"version":"1.0.1","stable":true}]""",
                "/forge/minecraft/1.20.4" => """[{"version":"49.0.9","files":[]},{"version":"49.0.12","files":[{"category":"installer","format":"jar"}]}]""",
                "/api/maven/versions/releases/net/neoforged/neoforge" => """{"versions":["20.4.8-beta","20.4.11","20.40.1","26.1.0.0-alpha.1+snapshot-1"]}""",
                "/api/maven/versions/releases/net/neoforged/forge" => """{"versions":["1.20.1-47.1.99"]}""",
                "/project/mohist/1.20.4/builds" => """[{"id":9},{"id":10}]""",
                "/v2/purpur/1.20.4" => """{"builds":{"latest":"10","all":["10",9]}}""",
                "/v2/purpur/1.20.4/10/download" => "mock jar",
                _ => throw new InvalidOperationException(request.RequestUri.ToString())
            };
            return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(body) });
        }
    }

    private readonly ServiceProvider _services;
    private readonly IServerTypeResolverFactory _factory;
    public ServerTypeResolverTests()
    {
        var services = new ServiceCollection().AddPCLServerCore();
        services.AddHttpClient(ServerTypeResolverFactory.ClientName).ConfigurePrimaryHttpMessageHandler(() => new Handler());
        _services = services.BuildServiceProvider();
        _factory = _services.GetRequiredService<IServerTypeResolverFactory>();
    }
    public void Dispose() => _services.Dispose();

    [Theory]
    [InlineData(" ", "2")]
    [InlineData(" Latest ", "2")]
    [InlineData("RECOMMENDED", "1")]
    [InlineData(" 1 ", "1")]
    [InlineData("missing", null)]
    public void SelectBuildRespectsExplicitChoice(string input, string? expected)
    {
        ServerVersion[] versions = [new("1.21", "1", "", "", IsRecommended: true),
            new("1.21", "2", "", "", IsLatest: true)];
        Assert.Equal(expected, versions.SelectBuild(input)?.Build);
    }

    [Theory]
    [InlineData(ServerType.Vanilla, "latest", "/server", false)]
    [InlineData(ServerType.Paper, "499", "/paper.jar", false)]
    [InlineData(ServerType.Spigot, "latest", "/BuildTools.jar", true)]
    [InlineData(ServerType.Fabric, "0.16.1", "/1.20.4/0.16.1/1.0.1/server/jar", false)]
    [InlineData(ServerType.Forge, "49.0.12", "/forge-1.20.4-49.0.12-installer.jar", true)]
    [InlineData(ServerType.NeoForge, "20.4.11", "/neoforge-20.4.11-installer.jar", true)]
    [InlineData(ServerType.Mohist, "10", "/builds/10/download", false)]
    [InlineData(ServerType.Purpur, "10", "/10/download", false)]
    public async Task ResolveBuildDownloadAndLaunch(ServerType type, string build, string suffix, bool installer)
    {
        var resolver = _factory.GetResolver(type);
        Assert.Equal(installer, resolver.RequiresInstallation);
        var versions = await resolver.ListVersionsAsync("1.20.4");
        var latest = Assert.Single(versions.Where(v => v.IsLatest));
        Assert.Equal(build, latest.Build);
        Assert.EndsWith(suffix, (await resolver.GetDownloadAsync(latest)).DownloadUrl);
        if (type == ServerType.Vanilla) Assert.Equal("12", latest.Metadata!["assetIndexId"]);
        var config = new ServerInstanceConfig("id", "test", type, "1.20.4", build, 2048, 512, "-Dname=\"a b\"", "java", ".", new(), new(), new(), new());
        var argFile = type is ServerType.Forge or ServerType.NeoForge;
        var args = await resolver.BuildLaunchArgsAsync(argFile ? "unix_args.txt" : "server file.jar", config);
        Assert.Contains("-Dname=a b", args.JvmArgs);
        Assert.Equal(!argFile, args.JvmArgs.Contains("-jar"));
        Assert.Equal(argFile ? "@unix_args.txt" : "server file.jar", args.JvmArgs.Last());
        Assert.Equal("nogui", Assert.Single(args.ProgramArgs));
    }

    [Fact]
    public async Task MatrixAndNeoForgeSpecialCases()
    {
        Assert.Equal(2, (await _factory.GetResolver(ServerType.Paper).ListMcVersionsAsync()).Count);
        var neo = _factory.GetResolver(ServerType.NeoForge);
        Assert.Equal("47.1.99", Assert.Single(await neo.ListVersionsAsync("1.20.1")).Build);
        Assert.Single(await neo.ListVersionsAsync("26.1-snapshot-1"));
        Assert.Empty(await neo.ListVersionsAsync("1.20.3"));
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => neo.ListVersionsAsync("1.20.4", new CancellationToken(true)));
    }

    [Fact]
    public async Task DownloadLatestAndRejectUnknownBuild()
    {
        var directory = Directory.CreateTempSubdirectory();
        try
        {
            var downloader = _services.GetRequiredService<IServerDownloader>();
            Assert.False((await downloader.DownloadAndInstallAsync(ServerType.Purpur, "1.20.4", "42", directory.FullName)).Success);
            var result = await downloader.DownloadAndInstallAsync(ServerType.Purpur, "1.20.4", "latest", directory.FullName);
            Assert.True(result.Success);
            Assert.Equal("mock jar", await File.ReadAllTextAsync(result.ServerJarPath));
        }
        finally { directory.Delete(true); }
    }
}
