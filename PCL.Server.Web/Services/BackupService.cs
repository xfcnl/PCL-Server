using System.Collections.Concurrent;
using System.Text.Json;
using PCL.Server.Web.Models;

namespace PCL.Server.Web.Services;

public class BackupService
{
    private readonly ConcurrentDictionary<string, ConcurrentDictionary<string, BackupEntry>> _backups = new();
    private readonly string _baseDataPath;

    public BackupService(IConfiguration configuration)
    {
        _baseDataPath = configuration["PCL_BASE_PATH"] ?? "/app/data";
        LoadBackups();
    }

    private void LoadBackups()
    {
        try
        {
            var backupsRoot = Path.Combine(_baseDataPath, "backups");
            if (!Directory.Exists(backupsRoot)) return;

            foreach (var serverDir in Directory.GetDirectories(backupsRoot))
            {
                var serverId = Path.GetFileName(serverDir);
                var serverBackups = _backups.GetOrAdd(serverId, _ => new ConcurrentDictionary<string, BackupEntry>());

                foreach (var backupDir in Directory.GetDirectories(serverDir))
                {
                    var backupId = Path.GetFileName(backupDir);
                    var metaPath = Path.Combine(backupDir, "backup.json");
                    if (File.Exists(metaPath))
                    {
                        try
                        {
                            var json = File.ReadAllText(metaPath);
                            var entry = JsonSerializer.Deserialize<BackupEntry>(json);
                            if (entry != null)
                            {
                                entry.Directory = backupDir;
                                serverBackups[backupId] = entry;
                            }
                        }
                        catch { }
                    }
                    else
                    {
                        // 兼容旧格式：单个 zip 文件
                        var zipFiles = Directory.GetFiles(backupDir, "*.zip");
                        if (zipFiles.Length > 0)
                        {
                            var info = new FileInfo(zipFiles[0]);
                            var entry = new BackupEntry
                            {
                                Id = backupId,
                                ServerId = serverId,
                                Name = Path.GetFileNameWithoutExtension(zipFiles[0]),
                                CreatedAt = info.CreationTimeUtc,
                                Size = info.Length,
                                Type = BackupType.Full,
                                Directory = backupDir
                            };
                            serverBackups[backupId] = entry;
                        }
                    }
                }
            }
        }
        catch { }
    }

    public IEnumerable<BackupDto> GetBackups(string serverId)
    {
        if (_backups.TryGetValue(serverId, out var serverBackups))
        {
            return serverBackups.Values.OrderByDescending(b => b.CreatedAt).Select(b => b.ToDto());
        }
        return Enumerable.Empty<BackupDto>();
    }

    public BackupDto? GetBackup(string serverId, string backupId)
    {
        if (_backups.TryGetValue(serverId, out var serverBackups) &&
            serverBackups.TryGetValue(backupId, out var backup))
        {
            return backup.ToDto();
        }
        return null;
    }

    public async Task<BackupDto?> CreateBackupAsync(string serverId, CreateBackupRequest request)
    {
        var serverBackups = _backups.GetOrAdd(serverId, _ => new ConcurrentDictionary<string, BackupEntry>());
        var backupId = Guid.NewGuid().ToString("N")[..12];
        var backupDir = Path.Combine(_baseDataPath, "backups", serverId, backupId);
        Directory.CreateDirectory(backupDir);

        // 实际应该复制服务器文件，这里简化处理
        var entry = new BackupEntry
        {
            Id = backupId,
            ServerId = serverId,
            Name = request.Name,
            CreatedAt = DateTime.UtcNow,
            Size = 0,
            Type = request.Type,
            Description = request.Description,
            Directory = backupDir
        };

        serverBackups[backupId] = entry;
        await SaveBackupMetaAsync(entry);
        return entry.ToDto();
    }

    public async Task<bool> RestoreBackupAsync(string serverId, string backupId)
    {
        if (!_backups.TryGetValue(serverId, out var serverBackups) ||
            !serverBackups.TryGetValue(backupId, out var backup))
        {
            return false;
        }

        // 实际应该恢复文件
        await Task.Delay(100);
        return true;
    }

    public async Task<bool> DeleteBackupAsync(string serverId, string backupId)
    {
        if (!_backups.TryGetValue(serverId, out var serverBackups))
            return false;

        if (serverBackups.TryRemove(backupId, out var backup))
        {
            try { Directory.Delete(backup.Directory, true); } catch { }
            return true;
        }
        return false;
    }

    private async Task SaveBackupMetaAsync(BackupEntry entry)
    {
        try
        {
            var metaPath = Path.Combine(entry.Directory, "backup.json");
            var json = JsonSerializer.Serialize(entry, new JsonSerializerOptions { WriteIndented = true });
            await File.WriteAllTextAsync(metaPath, json);
        }
        catch { }
    }

    private class BackupEntry
    {
        public string Id { get; set; } = "";
        public string ServerId { get; set; } = "";
        public string Name { get; set; } = "";
        public DateTime CreatedAt { get; set; }
        public long Size { get; set; }
        public BackupType Type { get; set; }
        public string Description { get; set; } = "";
        public string Directory { get; set; } = "";

        public BackupDto ToDto() => new(Id, ServerId, Name, CreatedAt, Size, Type, Description);
    }
}