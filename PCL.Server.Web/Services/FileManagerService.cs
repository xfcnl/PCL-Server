using System.IO.Compression;
using Microsoft.AspNetCore.Http;
using PCL.Server.Web.Models;

namespace PCL.Server.Web.Services;

public class FileManagerService
{
    private readonly string _baseDataPath;

    public FileManagerService(IConfiguration configuration)
    {
        _baseDataPath = configuration["PCL_BASE_PATH"] ?? "/app/data";
    }

    public IEnumerable<FileEntryDto> ListFiles(string serverId, string relativePath = "")
    {
        var serverDir = GetServerDirectory(serverId);
        var targetDir = Path.Combine(serverDir, relativePath.TrimStart('/', '\\'));
        
        if (!Directory.Exists(targetDir)) return Enumerable.Empty<FileEntryDto>();

        // 防止目录遍历攻击
        var fullServerDir = Path.GetFullPath(serverDir);
        var fullTargetDir = Path.GetFullPath(targetDir);
        if (!fullTargetDir.StartsWith(fullServerDir)) return Enumerable.Empty<FileEntryDto>();

        var entries = new List<FileEntryDto>();

        foreach (var dir in Directory.GetDirectories(targetDir))
        {
            var info = new DirectoryInfo(dir);
            entries.Add(new FileEntryDto
            {
                Name = info.Name,
                Path = Path.GetRelativePath(serverDir, dir).Replace('\\', '/'),
                IsDirectory = true,
                Size = 0,
                ModifiedAt = info.LastWriteTimeUtc
            });
        }

        foreach (var file in Directory.GetFiles(targetDir))
        {
            var info = new FileInfo(file);
            entries.Add(new FileEntryDto
            {
                Name = info.Name,
                Path = Path.GetRelativePath(serverDir, file).Replace('\\', '/'),
                IsDirectory = false,
                Size = info.Length,
                ModifiedAt = info.LastWriteTimeUtc
            });
        }

        return entries.OrderBy(e => e.IsDirectory ? 0 : 1).ThenBy(e => e.Name);
    }

    public async Task<(Stream? stream, string fileName, string contentType)> GetFileStreamAsync(string serverId, string relativePath)
    {
        var serverDir = GetServerDirectory(serverId);
        var filePath = Path.Combine(serverDir, relativePath.TrimStart('/', '\\'));
        
        var fullServerDir = Path.GetFullPath(serverDir);
        var fullFilePath = Path.GetFullPath(filePath);
        if (!fullFilePath.StartsWith(fullServerDir) || !File.Exists(fullFilePath)) 
            return (null, "", "");

        var stream = new FileStream(fullFilePath, FileMode.Open, FileAccess.Read, FileShare.Read, 4096, true);
        var fileName = Path.GetFileName(filePath);
        var contentType = GetContentType(fileName);
        
        return (stream, fileName, contentType);
    }

    public async Task<FileEntryDto> UploadFileAsync(string serverId, string relativePath, IFormFile file)
    {
        var serverDir = GetServerDirectory(serverId);
        var targetDir = Path.Combine(serverDir, relativePath.TrimStart('/', '\\'));
        
        var fullServerDir = Path.GetFullPath(serverDir);
        var fullTargetDir = Path.GetFullPath(targetDir);
        if (!fullTargetDir.StartsWith(fullServerDir)) throw new UnauthorizedAccessException();

        Directory.CreateDirectory(targetDir);
        var filePath = Path.Combine(targetDir, file.FileName);

        using (var stream = new FileStream(filePath, FileMode.Create))
        {
            await file.CopyToAsync(stream);
        }

        var info = new FileInfo(filePath);
        return new FileEntryDto
        {
            Name = info.Name,
            Path = Path.GetRelativePath(serverDir, filePath).Replace('\\', '/'),
            IsDirectory = false,
            Size = info.Length,
            ModifiedAt = info.LastWriteTimeUtc
        };
    }

    public async Task<bool> DeleteFileAsync(string serverId, string relativePath)
    {
        var serverDir = GetServerDirectory(serverId);
        var targetPath = Path.Combine(serverDir, relativePath.TrimStart('/', '\\'));
        
        var fullServerDir = Path.GetFullPath(serverDir);
        var fullTargetPath = Path.GetFullPath(targetPath);
        if (!fullTargetPath.StartsWith(fullServerDir)) return false;

        try
        {
            if (Directory.Exists(targetPath))
                Directory.Delete(targetPath, true);
            else if (File.Exists(targetPath))
                File.Delete(targetPath);
            else
                return false;
            return true;
        }
        catch { return false; }
    }

    public async Task<bool> CreateDirectoryAsync(string serverId, string relativePath)
    {
        var serverDir = GetServerDirectory(serverId);
        var targetPath = Path.Combine(serverDir, relativePath.TrimStart('/', '\\'));
        
        var fullServerDir = Path.GetFullPath(serverDir);
        var fullTargetPath = Path.GetFullPath(targetPath);
        if (!fullTargetPath.StartsWith(fullServerDir)) return false;

        try
        {
            Directory.CreateDirectory(targetPath);
            return true;
        }
        catch { return false; }
    }

    public async Task<bool> MoveFileAsync(string serverId, string sourcePath, string targetPath)
    {
        var serverDir = GetServerDirectory(serverId);
        var src = Path.Combine(serverDir, sourcePath.TrimStart('/', '\\'));
        var dst = Path.Combine(serverDir, targetPath.TrimStart('/', '\\'));
        
        var fullServerDir = Path.GetFullPath(serverDir);
        if (!Path.GetFullPath(src).StartsWith(fullServerDir) || !Path.GetFullPath(dst).StartsWith(fullServerDir))
            return false;

        try
        {
            if (File.Exists(src))
            {
                Directory.CreateDirectory(Path.GetDirectoryName(dst)!);
                File.Move(src, dst, true);
            }
            else if (Directory.Exists(src))
            {
                Directory.Move(src, dst);
            }
            else return false;
            return true;
        }
        catch { return false; }
    }

    public async Task<string?> CreateWorldBackupAsync(string serverId, string worldName)
    {
        var serverDir = GetServerDirectory(serverId);
        var worldPath = Path.Combine(serverDir, worldName);
        if (!Directory.Exists(worldPath)) return null;

        var backupDir = Path.Combine(_baseDataPath, "backups", serverId);
        Directory.CreateDirectory(backupDir);
        
        var backupName = $"{worldName}_{DateTime.UtcNow:yyyyMMdd_HHmmss}.zip";
        var backupPath = Path.Combine(backupDir, backupName);

        try
        {
            ZipFile.CreateFromDirectory(worldPath, backupPath, CompressionLevel.Fastest, false);
            return backupPath;
        }
        catch { return null; }
    }

    public string GetServerDirectory(string serverId)
    {
        return Path.Combine(_baseDataPath, "servers", serverId);
    }

    private static string GetContentType(string fileName)
    {
        var ext = Path.GetExtension(fileName).ToLowerInvariant();
        return ext switch
        {
            ".jar" => "application/java-archive",
            ".json" => "application/json",
            ".yml" or ".yaml" => "application/x-yaml",
            ".properties" => "text/plain",
            ".txt" => "text/plain",
            ".log" => "text/plain",
            ".zip" => "application/zip",
            ".png" => "image/png",
            ".jpg" or ".jpeg" => "image/jpeg",
            _ => "application/octet-stream"
        };
    }
}

public record FileEntryDto
{
    public string Name { get; set; } = "";
    public string Path { get; set; } = "";
    public bool IsDirectory { get; set; }
    public long Size { get; set; }
    public DateTime ModifiedAt { get; set; }
    public string SizeFormatted => Size > 1024 * 1024 ? $"{Size / (1024.0 * 1024):F1} MB" : Size > 1024 ? $"{Size / 1024.0:F1} KB" : $"{Size} B";
}