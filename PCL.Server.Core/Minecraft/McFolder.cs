using System.Collections.Concurrent;
using System.Text.RegularExpressions;
using Newtonsoft.Json;
using Newtonsoft.Json.Linq;

namespace PCL.Server.Core.Minecraft;

/// <summary>
/// Minecraft 文件夹类型
/// </summary>
public enum McFolderType
{
    Vanilla,
    RenamedVanilla,
    Custom
}

/// <summary>
/// Minecraft 文件夹信息
/// </summary>
public class McFolder
{
    public string Name { get; set; } = "";
    public string Location { get; set; } = "";
    public McFolderType Type { get; set; } = McFolderType.Custom;

    public override bool Equals(object? obj)
    {
        return obj is McFolder folder &&
               Name == folder.Name &&
               PathEquals(Location, folder.Location) &&
               Type == folder.Type;
    }

    public override int GetHashCode() => HashCode.Combine(Name, Location.ToLowerInvariant(), Type);

    public override string ToString() => Location;

    private static bool PathEquals(string a, string b)
    {
        try
        {
            return Path.GetFullPath(a).Equals(Path.GetFullPath(b), StringComparison.OrdinalIgnoreCase);
        }
        catch { return a.Equals(b, StringComparison.OrdinalIgnoreCase); }
    }
}

/// <summary>
/// Minecraft 文件夹管理器
/// </summary>
public class McFolderManager
{
    private readonly string _appDataPath;
    private readonly string _basePath;
    private List<McFolder> _folders = new();
    private string? _selectedFolder;

    public IReadOnlyList<McFolder> Folders => _folders.AsReadOnly();

    public string? SelectedFolder
    {
        get => _selectedFolder;
        set
        {
            if (value is not null && !PathEquals(_selectedFolder, value))
            {
                _selectedFolder = NormalizePath(value);
                SelectedFolderChanged?.Invoke(this, _selectedFolder);
            }
        }
    }

    public event EventHandler<string>? SelectedFolderChanged;

    public McFolderManager(string? basePath = null, string? appDataPath = null)
    {
        _basePath = NormalizePath(basePath ?? AppContext.BaseDirectory);
        _appDataPath = NormalizePath(appDataPath ?? Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData));
        LoadFolders();
    }

    /// <summary>
    /// 加载 Minecraft 文件夹列表
    /// </summary>
    public void LoadFolders()
    {
        var folders = new List<McFolder>();

        // 扫描当前目录
        ScanCurrentDirectory(folders);

        // 扫描官方启动器目录
        ScanOfficialDirectory(folders);

        // 读取自定义文件夹配置
        LoadCustomFolders(folders);

        // 如果没有可用文件夹，创建默认 .minecraft
        if (!folders.Any())
        {
            string defaultPath = Path.Combine(_basePath, ".minecraft");
            Directory.CreateDirectory(Path.Combine(defaultPath, "versions"));
            folders.Add(new McFolder { Name = "当前文件夹", Location = defaultPath, Type = McFolderType.Vanilla });
        }

        // 为每个文件夹创建 launcher_profiles.json
        foreach (var folder in folders)
        {
            CreateLauncherProfilesJson(folder.Location);
        }

        _folders = folders;

        // 恢复上次选择的文件夹
        if (_selectedFolder is not null && folders.Any(f => PathEquals(f.Location, _selectedFolder)))
        {
            // 保持原选择
        }
        else if (folders.Count > 0)
        {
            _selectedFolder = folders[0].Location;
        }
    }

    private void ScanCurrentDirectory(List<McFolder> folders)
    {
        try
        {
            // PCL 所在目录
            string baseVersions = Path.Combine(_basePath, "versions");
            if (Directory.Exists(baseVersions))
            {
                folders.Add(new McFolder { Name = "当前文件夹", Location = _basePath, Type = McFolderType.Vanilla });
            }

            // PCL 所在目录的子目录
            foreach (var dir in Directory.GetDirectories(_basePath))
            {
                string versionsPath = Path.Combine(dir, "versions");
                if (Directory.Exists(versionsPath) || Path.GetFileName(dir) == ".minecraft")
                {
                    folders.Add(new McFolder
                    {
                        Name = "当前文件夹",
                        Location = NormalizePath(dir),
                        Type = McFolderType.Vanilla
                    });
                }
            }
        }
        catch (Exception ex)
        {
            Debug.WriteLine($"扫描当前目录失败: {ex.Message}");
        }
    }

    private void ScanOfficialDirectory(List<McFolder> folders)
    {
        try
        {
            string mojangPath = Path.Combine(_appDataPath, ".minecraft");
            if (Directory.Exists(Path.Combine(mojangPath, "versions")))
            {
                // 避免重复添加
                if (!folders.Any(f => PathEquals(f.Location, mojangPath)))
                {
                    folders.Add(new McFolder
                    {
                        Name = "官方启动器文件夹",
                        Location = mojangPath,
                        Type = McFolderType.Vanilla
                    });
                }
            }
        }
        catch (Exception ex)
        {
            Debug.WriteLine($"扫描官方目录失败: {ex.Message}");
        }
    }

    private void LoadCustomFolders(List<McFolder> folders)
    {
        // 从配置读取自定义文件夹
        // 格式: 名称>路径|名称>路径
        string configPath = Path.Combine(_basePath, "PCL", "folders.json");
        if (File.Exists(configPath))
        {
            try
            {
                var config = JObject.Parse(File.ReadAllText(configPath));
                if (config["folders"] is JArray arr)
                {
                    foreach (var item in arr.OfType<JObject>())
                    {
                        string name = item["name"]?.ToString() ?? "";
                        string path = item["path"]?.ToString() ?? "";
                        if (!string.IsNullOrEmpty(name) && !string.IsNullOrEmpty(path) && path.EndsWith(Path.DirectorySeparatorChar))
                        {
                            try
                            {
                                // 检查权限
                                var testFile = Path.Combine(path, ".pcl_write_test");
                                File.WriteAllText(testFile, "test");
                                File.Delete(testFile);

                                // 检查是否已存在
                                var existing = folders.FirstOrDefault(f => PathEquals(f.Location, path));
                                if (existing is not null)
                                {
                                    existing.Name = name;
                                    existing.Type = McFolderType.RenamedVanilla;
                                }
                                else
                                {
                                    folders.Add(new McFolder { Name = name, Location = NormalizePath(path), Type = McFolderType.Custom });
                                }
                            }
                            catch (Exception ex)
                            {
                                Debug.WriteLine($"无法访问自定义文件夹 {path}: {ex.Message}");
                            }
                        }
                    }
                }
            }
            catch (Exception ex)
            {
                Debug.WriteLine($"读取自定义文件夹配置失败: {ex.Message}");
            }
        }

        // 保存回配置（同步）
        SaveCustomFolders(folders);
    }

    private void SaveCustomFolders(List<McFolder> folders)
    {
        try
        {
            string configDir = Path.Combine(_basePath, "PCL");
            Directory.CreateDirectory(configDir);

            var customFolders = folders.Where(f => f.Type != McFolderType.Vanilla).ToList();
            var config = new JObject
            {
                ["folders"] = new JArray(customFolders.Select(f => new JObject
                {
                    ["name"] = f.Name,
                    ["path"] = f.Location
                }))
            };

            File.WriteAllText(Path.Combine(configDir, "folders.json"), config.ToString(Formatting.Indented));
        }
        catch (Exception ex)
        {
            Debug.WriteLine($"保存自定义文件夹配置失败: {ex.Message}");
        }
    }

    /// <summary>
    /// 添加自定义文件夹
    /// </summary>
    public bool AddCustomFolder(string name, string path)
    {
        path = NormalizePath(path);
        if (!path.EndsWith(Path.DirectorySeparatorChar))
            path += Path.DirectorySeparatorChar;

        if (!Directory.Exists(Path.Combine(path, "versions")))
            return false;

        try
        {
            // 测试写入权限
            var testFile = Path.Combine(path, ".pcl_write_test");
            File.WriteAllText(testFile, "test");
            File.Delete(testFile);
        }
        catch
        {
            return false;
        }

        var existing = _folders.FirstOrDefault(f => PathEquals(f.Location, path));
        if (existing is not null)
        {
            existing.Name = name;
            existing.Type = McFolderType.RenamedVanilla;
        }
        else
        {
            _folders.Add(new McFolder { Name = name, Location = path, Type = McFolderType.Custom });
        }

        SaveCustomFolders(_folders);
        return true;
    }

    /// <summary>
    /// 移除自定义文件夹
    /// </summary>
    public bool RemoveCustomFolder(string path)
    {
        path = NormalizePath(path);
        var folder = _folders.FirstOrDefault(f => PathEquals(f.Location, path) && f.Type != McFolderType.Vanilla);
        if (folder is null) return false;

        _folders.Remove(folder);
        SaveCustomFolders(_folders);

        if (PathEquals(_selectedFolder, path))
            _selectedFolder = _folders.FirstOrDefault()?.Location;

        return true;
    }

    /// <summary>
    /// 为文件夹创建 launcher_profiles.json
    /// </summary>
    private static void CreateLauncherProfilesJson(string folder)
    {
        string profilePath = Path.Combine(folder, "launcher_profiles.json");
        if (File.Exists(profilePath)) return;

        try
        {
            var json = new JObject
            {
                ["profiles"] = new JObject
                {
                    ["PCL"] = new JObject
                    {
                        ["icon"] = "Grass",
                        ["name"] = "PCL",
                        ["lastVersionId"] = "latest-release",
                        ["type"] = "latest-release",
                        ["lastUsed"] = DateTime.Now.ToString("yyyy-MM-ddTHH:mm:ss.fffffffZ")
                    }
                },
                ["selectedProfile"] = "PCL",
                ["clientToken"] = Guid.NewGuid().ToString("N")
            };

            File.WriteAllText(profilePath, json.ToString(Formatting.Indented), System.Text.Encoding.GetEncoding("GB18030"));
            Debug.WriteLine($"已创建 launcher_profiles.json: {folder}");
        }
        catch (Exception ex)
        {
            Debug.WriteLine($"创建 launcher_profiles.json 失败 ({folder}): {ex.Message}");
        }
    }

    private static string NormalizePath(string path)
    {
        try
        {
            return Path.GetFullPath(path).TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar) + Path.DirectorySeparatorChar;
        }
        catch { return path; }
    }

    private static bool PathEquals(string? a, string? b)
    {
        if (a is null || b is null) return false;
        try
        {
            return Path.GetFullPath(a).Equals(Path.GetFullPath(b), StringComparison.OrdinalIgnoreCase);
        }
        catch { return a.Equals(b, StringComparison.OrdinalIgnoreCase); }
    }
}