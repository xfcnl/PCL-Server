using Microsoft.AspNetCore.Mvc;
using PCL.Server.Web.Models;
using PCL.Server.Web.Services;

namespace PCL.Server.Web.Controllers;

[ApiController]
[Route("api/servers/{serverId}/plugins-mods")]
public class PluginsModsController : ControllerBase
{
    private readonly PluginModService _pluginModService;
    private readonly FileManagerService _fileManager;

    public PluginsModsController(PluginModService pluginModService, FileManagerService fileManager)
    {
        _pluginModService = pluginModService;
        _fileManager = fileManager;
    }

    [HttpGet]
    public ActionResult<IEnumerable<PluginModDto>> GetPluginsMods(string serverId)
    {
        return Ok(_pluginModService.GetPluginsMods(serverId));
    }

    [HttpPost]
    public async Task<ActionResult<PluginModDto>> AddPluginMod(string serverId, [FromBody] AddPluginModRequest request)
    {
        var result = await _pluginModService.AddPluginModAsync(serverId, request);
        return result is not null ? Ok(result) : BadRequest("添加失败");
    }

    [HttpPost("upload")]
    [RequestSizeLimit(100_000_000)]
    public async Task<ActionResult<PluginModDto>> UploadPluginMod(string serverId, [FromForm] IFormFile file, [FromForm] PluginModType type, [FromForm] bool enabled = true)
    {
        if (file == null || file.Length == 0) return BadRequest("无文件");
        if (!file.FileName.EndsWith(".jar", StringComparison.OrdinalIgnoreCase)) return BadRequest("仅支持 .jar 文件");

        var uploaded = await _fileManager.UploadFileAsync(serverId, "uploads", file);
        
        var request = new AddPluginModRequest(Path.GetFileNameWithoutExtension(file.FileName), type, uploaded.Path, enabled);
        
        var result = await _pluginModService.AddPluginModAsync(serverId, request);
        return result is not null ? Ok(result) : BadRequest("安装失败");
    }

    [HttpPut("{modId}")]
    public async Task<ActionResult<PluginModDto>> UpdatePluginMod(string serverId, string modId, [FromBody] PluginModDto request)
    {
        var result = await _pluginModService.UpdatePluginModAsync(serverId, modId, request);
        return result is not null ? Ok(result) : NotFound();
    }

    [HttpDelete("{modId}")]
    public async Task<ActionResult> RemovePluginMod(string serverId, string modId)
    {
        var result = await _pluginModService.RemovePluginModAsync(serverId, modId);
        return result ? Ok() : NotFound();
    }

    [HttpPost("{modId}/toggle")]
    public async Task<ActionResult<PluginModDto>> TogglePluginMod(string serverId, string modId)
    {
        var result = await _pluginModService.TogglePluginModAsync(serverId, modId);
        return result is not null ? Ok(result) : NotFound();
    }
}