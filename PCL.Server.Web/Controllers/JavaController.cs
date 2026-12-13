using Microsoft.AspNetCore.Mvc;
using PCL.Server.Core.Java;

namespace PCL.Server.Web.Controllers;

[ApiController]
[Route("api/java")]
public class JavaController(JavaManager manager) : ControllerBase
{
    [HttpGet]
    [HttpPost("detect")]
    public async Task<IEnumerable<JavaVersionDto>> GetJavaVersions(CancellationToken ct) =>
        (await manager.SearchJavaAsync(ct)).Select(ToDto);

    [HttpGet("recommended")]
    public async Task<ActionResult<JavaVersionDto>> GetRecommendedJava([FromQuery] string mcVersion, CancellationToken ct)
    {
        if (!Version.TryParse(mcVersion.Split('-')[0], out var version)) return BadRequest("无法解析 Minecraft 版本");
        int minimum = version.Major >= 26 ? 25 : version >= new Version(1, 20, 5) ? 21 :
            version.Minor >= 18 ? 17 : version.Minor == 17 ? 16 : 8;
        var java = (await manager.SearchJavaAsync(ct)).Where(j => j.Version?.Major >= minimum)
            .OrderBy(j => j.Version).FirstOrDefault();
        return java == null ? NotFound() : Ok(ToDto(java));
    }

    private static JavaVersionDto ToDto(JavaInstallation java) => new()
    {
        Path = java.Path, JavaHome = java.Path, Version = java.Version?.Major ?? 0,
        VersionString = java.Version?.ToString() ?? "", Architecture = java.Architecture ?? "",
        Vendor = java.Vendor ?? "", IsJdk = System.IO.File.Exists(System.IO.Path.Combine(java.Path, "bin",
            OperatingSystem.IsWindows() ? "javac.exe" : "javac"))
    };
}

public record JavaVersionDto
{
    public string Path { get; set; } = "";
    public int Version { get; set; }
    public string VersionString { get; set; } = "";
    public string Architecture { get; set; } = "";
    public string Vendor { get; set; } = "";
    public bool IsJdk { get; set; }
    public string JavaHome { get; set; } = "";
}
