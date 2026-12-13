using Microsoft.AspNetCore.Mvc;
using PCL.Server.Web.Models;
using PCL.Server.Web.Services;

namespace PCL.Server.Web.Controllers;

[ApiController]
[Route("api/servers/{serverId}/backups")]
public class BackupsController : ControllerBase
{
    private readonly BackupService _backupService;

    public BackupsController(BackupService backupService)
    {
        _backupService = backupService;
    }

    [HttpGet]
    public ActionResult<IEnumerable<BackupDto>> GetBackups(string serverId)
    {
        return Ok(_backupService.GetBackups(serverId));
    }

    [HttpGet("{backupId}")]
    public ActionResult<BackupDto> GetBackup(string serverId, string backupId)
    {
        var backup = _backupService.GetBackup(serverId, backupId);
        return backup is not null ? Ok(backup) : NotFound();
    }

    [HttpPost]
    public async Task<ActionResult<BackupDto>> CreateBackup(string serverId, [FromBody] CreateBackupRequest request)
    {
        var backup = await _backupService.CreateBackupAsync(serverId, request);
        return backup is not null ? Ok(backup) : BadRequest("创建备份失败");
    }

    [HttpPost("{backupId}/restore")]
    public async Task<ActionResult> RestoreBackup(string serverId, string backupId)
    {
        var result = await _backupService.RestoreBackupAsync(serverId, backupId);
        return result ? Ok() : BadRequest("恢复备份失败");
    }

    [HttpDelete("{backupId}")]
    public async Task<ActionResult> DeleteBackup(string serverId, string backupId)
    {
        var result = await _backupService.DeleteBackupAsync(serverId, backupId);
        return result ? Ok() : BadRequest("删除备份失败");
    }
}