using System.Collections.Concurrent;
using System.Text.RegularExpressions;
using PCL.Server.Web.Models;

namespace PCL.Server.Web.Services;

public class PluginModService
{
    private readonly ConcurrentDictionary<string, ConcurrentDictionary<string, PluginModEntry>> _pluginsMods = new();
    private readonly FileManagerService _fileManager;

    public PluginModService(FileManagerService fileManager)
    {
        _fileManager = fileManager;
    }

    public IEnumerable<PluginModDto> GetPluginsMods(string serverId)
    {
        if (_pluginsMods.TryGetValue(serverId, out var serverItems))
        {
            return serverItems.Values.Select(p => p.ToDto());
        }
        return Enumerable.Empty<PluginModDto>();
    }

    public async Task<PluginModDto?> AddPluginModAsync(string serverId, AddPluginModRequest request)
    {
        var serverItems = _pluginsMods.GetOrAdd(serverId, _ => new ConcurrentDictionary<string, PluginModEntry>());
        var modId = Guid.NewGuid().ToString("N")[..12];

        // 从文件名推断版本
        var version = ExtractVersionFromFileName(request.FilePath) ?? "1.0.0";
        var name = request.Name ?? ExtractNameFromFileName(request.FilePath) ?? Path.GetFileNameWithoutExtension(request.FilePath);

        // 确定目标目录
        var targetDir = request.Type switch
        {
            PluginModType.Plugin => "plugins",
            PluginModType.Mod => "mods",
            PluginModType.Datapack => "world/datapacks",
            PluginModType.ResourcePack => "resourcepacks",
            _ => "plugins"
        };

        var targetPath = Path.Combine(targetDir, Path.GetFileName(request.FilePath)).Replace('\\', '/');

        // 如果文件不在目标目录，复制它
        var serverDir = _fileManager.GetServerDirectory(serverId);
        var sourceFullPath = Path.Combine(serverDir, request.FilePath);
        var targetFullPath = Path.Combine(serverDir, targetPath);
        
        if (File.Exists(sourceFullPath) && !Path.GetFullPath(sourceFullPath).Equals(Path.GetFullPath(targetFullPath)))
        {
            Directory.CreateDirectory(Path.GetDirectoryName(targetFullPath)!);
            File.Copy(sourceFullPath, targetFullPath, true);
        }

        var entry = new PluginModEntry
        {
            Id = modId,
            ServerId = serverId,
            Name = name,
            Version = version,
            Type = request.Type,
            Enabled = request.Enabled,
            FilePath = targetPath,
            OriginalFileName = Path.GetFileName(request.FilePath)
        };

        // 如果禁用，重命名文件
        if (!entry.Enabled)
        {
            DisablePluginModFile(serverDir, entry);
        }

        serverItems[modId] = entry;
        return entry.ToDto();
    }

    public async Task<PluginModDto?> UpdatePluginModAsync(string serverId, string modId, PluginModDto request)
    {
        if (!_pluginsMods.TryGetValue(serverId, out var serverItems) ||
            !serverItems.TryGetValue(modId, out var entry))
        {
            return null;
        }

        var wasEnabled = entry.Enabled;
        entry.Name = request.Name;
        entry.Version = request.Version;
        entry.Type = request.Type;
        entry.Enabled = request.Enabled;
        entry.FilePath = request.FilePath;

        // 处理启用状态变化
        if (wasEnabled != entry.Enabled)
        {
            var serverDir = _fileManager.GetServerDirectory(serverId);
            if (entry.Enabled)
                EnablePluginModFile(serverDir, entry);
            else
                DisablePluginModFile(serverDir, entry);
        }

        return entry.ToDto();
    }

    public async Task<bool> RemovePluginModAsync(string serverId, string modId)
    {
        if (!_pluginsMods.TryGetValue(serverId, out var serverItems))
            return false;

        if (serverItems.TryRemove(modId, out var entry))
        {
            // 删除物理文件
            var serverDir = _fileManager.GetServerDirectory(serverId);
            var filePath = Path.Combine(serverDir, entry.FilePath);
            try { if (File.Exists(filePath)) File.Delete(filePath); } catch { }
            return true;
        }
        return false;
    }

    public async Task<PluginModDto?> TogglePluginModAsync(string serverId, string modId)
    {
        if (!_pluginsMods.TryGetValue(serverId, out var serverItems) ||
            !serverItems.TryGetValue(modId, out var entry))
        {
            return null;
        }

        entry.Enabled = !entry.Enabled;
        var serverDir = _fileManager.GetServerDirectory(serverId);
        
        if (entry.Enabled)
            EnablePluginModFile(serverDir, entry);
        else
            DisablePluginModFile(serverDir, entry);

        return entry.ToDto();
    }

    private void EnablePluginModFile(string serverDir, PluginModEntry entry)
    {
        var disabledPath = Path.Combine(serverDir, entry.FilePath + ".disabled");
        var enabledPath = Path.Combine(serverDir, entry.FilePath);
        
        if (File.Exists(disabledPath))
        {
            try { File.Move(disabledPath, enabledPath, true); } catch { }
        }
    }

    private void DisablePluginModFile(string serverDir, PluginModEntry entry)
    {
        var enabledPath = Path.Combine(serverDir, entry.FilePath);
        var disabledPath = Path.Combine(serverDir, entry.FilePath + ".disabled");
        
        if (File.Exists(enabledPath))
        {
            try { File.Move(enabledPath, disabledPath, true); } catch { }
        }
    }

    private static string? ExtractVersionFromFileName(string filePath)
    {
        var fileName = Path.GetFileNameWithoutExtension(filePath);
        // 常见模式: name-1.2.3.jar, name-1.2.3-beta.jar, name-v1.2.3.jar
        var match = Regex.Match(fileName, @"[-_v](\d+\.\d+\.\d+[-_a-zA-Z0-9]*)$");
        if (match.Success) return match.Groups[1].Value;
        
        match = Regex.Match(fileName, @"(\d+\.\d+\.\d+[-_a-zA-Z0-9]*)$");
        if (match.Success) return match.Groups[1].Value;
        
        return null;
    }

    private static string? ExtractNameFromFileName(string filePath)
    {
        var fileName = Path.GetFileNameWithoutExtension(filePath);
        // 移除版本部分
        var name = Regex.Replace(fileName, @"[-_v]\d+\.\d+\.\d+[-_a-zA-Z0-9]*$", "");
        name = Regex.Replace(name, @"-\d+\.\d+\.\d+[-_a-zA-Z0-9]*$", "");
        return string.IsNullOrWhiteSpace(name) ? null : name;
    }

    private class PluginModEntry
    {
        public string Id { get; set; } = "";
        public string ServerId { get; set; } = "";
        public string Name { get; set; } = "";
        public string Version { get; set; } = "";
        public PluginModType Type { get; set; }
        public bool Enabled { get; set; }
        public string FilePath { get; set; } = "";
        public string OriginalFileName { get; set; } = "";

        public PluginModDto ToDto() => new(Id, ServerId, Name, Version, Type, Enabled, FilePath);
    }
}