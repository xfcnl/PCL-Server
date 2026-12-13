using Microsoft.AspNetCore.Mvc;
using PCL.Server.Web.Services;

namespace PCL.Server.Web.Controllers;

[ApiController]
[Route("api/servers/{serverId}/files")]
public class FilesController : ControllerBase
{
    private readonly FileManagerService _fileManager;

    public FilesController(FileManagerService fileManager)
    {
        _fileManager = fileManager;
    }

    [HttpGet]
    public ActionResult<IEnumerable<FileEntryDto>> ListFiles(string serverId, [FromQuery] string path = "")
    {
        var files = _fileManager.ListFiles(serverId, path);
        return Ok(files);
    }

    [HttpGet("download")]
    public async Task<IActionResult> DownloadFile(string serverId, [FromQuery] string path)
    {
        var (stream, fileName, contentType) = await _fileManager.GetFileStreamAsync(serverId, path);
        if (stream == null) return NotFound();
        return File(stream, contentType, fileName);
    }

    [HttpPost("upload")]
    [RequestSizeLimit(100_000_000)] // 100MB
    public async Task<ActionResult<FileEntryDto>> UploadFile(string serverId, [FromQuery] string path, IFormFile file)
    {
        if (file == null || file.Length == 0) return BadRequest("无文件");
        
        var result = await _fileManager.UploadFileAsync(serverId, path, file);
        return Ok(result);
    }

    [HttpDelete]
    public async Task<ActionResult> DeleteFile(string serverId, [FromQuery] string path)
    {
        var result = await _fileManager.DeleteFileAsync(serverId, path);
        return result ? Ok() : NotFound();
    }

    [HttpPost("mkdir")]
    public async Task<ActionResult> CreateDirectory(string serverId, [FromQuery] string path)
    {
        var result = await _fileManager.CreateDirectoryAsync(serverId, path);
        return result ? Ok() : BadRequest("创建失败");
    }

    [HttpPost("move")]
    public async Task<ActionResult> MoveFile(string serverId, [FromBody] MoveFileRequest request)
    {
        var result = await _fileManager.MoveFileAsync(serverId, request.SourcePath, request.TargetPath);
        return result ? Ok() : BadRequest("移动失败");
    }
}

public record MoveFileRequest(string SourcePath, string TargetPath);