using Microsoft.AspNetCore.Mvc;
using PCL.Server.Core.Download;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;
using PCL.Server.Web.Models;

namespace PCL.Server.Web.Controllers;

[ApiController]
[Route("api/server-types")]
public sealed class ServerTypesController(IServerTypeResolverFactory factory) : ControllerBase
{
    private static ServerTypeMetadataDto Describe(IServerTypeResolver resolver)
    {
        var meta = ServerTypes.GetMetadata(resolver.Type);
        return new(meta.Type, resolver.DisplayName, meta.Description, meta.WebsiteUrl, meta.ApiUrl,
            meta.SupportsPlugins, meta.SupportsMods, resolver.SupportedMcVersions.ToArray());
    }

    [HttpGet]
    public IEnumerable<ServerTypeMetadataDto> GetAll() => factory.GetAllResolvers().Select(Describe);

    [HttpGet("{type}")]
    public IActionResult Get(ServerType type) => factory.TryGetResolver(type, out var resolver) ? Ok(Describe(resolver)) : NotFound();

    [HttpGet("{type}/versions")]
    public async Task<IActionResult> Matrix(ServerType type, CancellationToken ct)
    {
        if (!factory.TryGetResolver(type, out var resolver)) return NotFound();
        return Ok(await resolver.ListMcVersionsAsync(ct));
    }

    [HttpGet("{type}/versions/{mcVersion}")]
    public async Task<IActionResult> Versions(ServerType type, string mcVersion, CancellationToken ct)
    {
        if (!factory.TryGetResolver(type, out var resolver)) return NotFound();
        return Ok(await resolver.ListVersionsAsync(mcVersion, ct));
    }

    [HttpGet("{type}/versions/{mcVersion}/builds/{build}/download")]
    public async Task<IActionResult> Download(ServerType type, string mcVersion, string build, CancellationToken ct)
    {
        if (!factory.TryGetResolver(type, out var resolver)) return NotFound();
        var version = (await resolver.ListVersionsAsync(mcVersion, ct)).SelectBuild(build);
        return version == null ? NotFound() : Ok(await resolver.GetDownloadAsync(version, ct));
    }

    [HttpPost("{type}/launch-args")]
    public async Task<IActionResult> Launch(ServerType type, [FromBody] ServerInstanceConfig config, CancellationToken ct)
    {
        if (!factory.TryGetResolver(type, out var resolver)) return NotFound();
        if (type != config.Type) return BadRequest();
        if (resolver.RequiresInstallation) return BadRequest("请使用安装后的实际入口生成启动参数");
        return Ok(await resolver.BuildLaunchArgsAsync("server.jar", config, ct));
    }
}
