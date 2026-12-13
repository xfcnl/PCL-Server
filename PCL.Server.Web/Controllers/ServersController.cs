using Microsoft.AspNetCore.Mvc;
using PCL.Server.Web.Models;
using PCL.Server.Web.Services;

namespace PCL.Server.Web.Controllers;

[ApiController]
[Route("api/servers")]
public class ServersController : ControllerBase
{
    private readonly ServerManagerService _serverManager;

    public ServersController(ServerManagerService serverManager)
    {
        _serverManager = serverManager;
    }

    [HttpGet]
    public async Task<ActionResult<IEnumerable<ServerDto>>> GetServers()
    {
        return Ok(await _serverManager.GetAllServersAsync(HttpContext.RequestAborted));
    }

    [HttpGet("{id}")]
    public async Task<ActionResult<ServerDto>> GetServer(string id)
    {
        var server = await _serverManager.GetServerAsync(id, HttpContext.RequestAborted);
        return server is not null ? Ok(server) : NotFound();
    }

    [HttpPost]
    public async Task<ActionResult<ServerActionResponse>> CreateServer([FromBody] CreateServerRequest request)
    {
        var result = await _serverManager.CreateServerAsync(request, HttpContext.RequestAborted);
        return result.Success ? Ok(result) : BadRequest(result);
    }

    [HttpPut("{id}")]
    public async Task<ActionResult<ServerActionResponse>> UpdateServer(string id, [FromBody] UpdateServerRequest request)
    {
        var result = await _serverManager.UpdateServerAsync(id, request);
        return result.Success ? Ok(result) : NotFound(result);
    }

    [HttpDelete("{id}")]
    public async Task<ActionResult<ServerActionResponse>> DeleteServer(string id, [FromQuery] bool deleteFiles = false)
    {
        var result = await _serverManager.DeleteServerAsync(id, deleteFiles);
        return result.Success ? Ok(result) : NotFound(result);
    }

    [HttpPost("{id}/start")]
    public async Task<ActionResult<ServerActionResponse>> StartServer(string id)
    {
        var result = await _serverManager.StartServerAsync(id);
        return result.Success ? Ok(result) : BadRequest(result);
    }

    [HttpPost("{id}/stop")]
    public async Task<ActionResult<ServerActionResponse>> StopServer(string id)
    {
        var result = await _serverManager.StopServerAsync(id);
        return result.Success ? Ok(result) : BadRequest(result);
    }

    [HttpPost("{id}/restart")]
    public async Task<ActionResult<ServerActionResponse>> RestartServer(string id)
    {
        var result = await _serverManager.RestartServerAsync(id);
        return result.Success ? Ok(result) : BadRequest(result);
    }

    [HttpPost("{id}/command")]
    public async Task<IActionResult> SendCommand(string id, [FromBody] SendCommandRequest request)
    {
        try
        {
            await _serverManager.SendCommandAsync(id, request.Command);
            return Ok(new { success = true });
        }
        catch (ArgumentException) { return BadRequest(new { success = false, message = "命令格式无效" }); }
        catch (Exception ex) when (ex is InvalidOperationException or IOException)
        {
            return Conflict(new { success = false, message = "实例未运行或无法写入控制台" });
        }
    }
}