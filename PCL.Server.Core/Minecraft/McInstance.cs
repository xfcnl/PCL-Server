using System.Collections.Concurrent;
using System.Diagnostics;
using System.IO.Compression;
using System.Text.RegularExpressions;
using Newtonsoft.Json;
using Newtonsoft.Json.Linq;

namespace PCL.Server.Core.Minecraft;

/// <summary>
/// Minecraft 版本实例状态
/// </summary>
public enum McInstanceState
{
    Error,
    Original,
    Snapshot,
    Fool,
    OptiFine,
    Old,
    Forge,
    NeoForge,
    LiteLoader,
    Fabric,
    Paper,
    Purpur,
    Mohist,
    Custom
}

/// <summary>
/// 版本卡片显示类型
/// </summary>
public enum McInstanceCardType
{
    Auto = 0,
    Hidden = 1,
    Vanilla = 2,
    Snapshot = 3,
    Fool = 4,
    OptiFine = 5,
    Old = 6,
    Forge = 7,
    NeoForge = 8,
    Fabric = 9,
    LiteLoader = 10,
    Paper = 11,
    Purpur = 12,
    Mohist = 13,
    Custom = 14
}

/// <summary>
/// Minecraft 版本实例
/// </summary>
public class McInstance
{
    private readonly string _basePath;
    private string? _name;
    private string? _jsonText;
    private JObject? _jsonObject;
    private JObject? _jsonVersion;
    private string? _inheritName;
    private bool _isHmclFormatJson;
    private bool _isLoaded;
    private McVersion? _version;

    /// <summary>
    /// 版本文件夹路径，以分隔符结尾。
    /// </summary>
    public string PathVersion { get; }

    /// <summary>
    /// 应用版本隔离后，该版本所对应的 Minecraft 根文件夹，以分隔符结尾。
    /// </summary>
    public string PathIndie { get; }

    /// <summary>
    /// 该版本的版本文件夹名称。
    /// </summary>
    public string Name => _name ??= Path.GetFileName(PathVersion.TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar));

    /// <summary>
    /// 显示的描述文本。
    /// </summary>
    public string Info { get; private set; } = "该版本未被加载";

    /// <summary>
    /// 该版本的列表检查原始结果，不受自定义影响。
    /// </summary>
    public McInstanceState State { get; private set; } = McInstanceState.Error;

    /// <summary>
    /// 显示的版本图标路径。
    /// </summary>
    public string Logo { get; private set; } = "";

    /// <summary>
    /// 是否为收藏的版本。
    /// </summary>
    public bool IsStar { get; private set; }

    /// <summary>
    /// 强制版本分类。
    /// </summary>
    public McInstanceCardType DisplayType { get; private set; } = McInstanceCardType.Auto;

    /// <summary>
    /// 该版本是否可以安装 Mod。
    /// </summary>
    public bool Modable => Version.ModLoaders != ModLoaders.None || DisplayType == McInstanceCardType.Custom;

    /// <summary>
    /// 版本信息。
    /// </summary>
    public McVersion Version
    {
        get
        {
            if (_version is not null) return _version;
            try
            {
                var result = new McVersion(Name, JsonObject, JsonVersion);
                _version = result;
                if (result.VanillaName == "Unknown") Info = "PCL 无法识别该版本的 MC 版本号";
            }
            catch (Exception ex)
            {
                Debug.WriteLine($"识别 Minecraft 版本时出错: {ex.Message}");
                _version = new McVersion("Unknown");
                Info = "无法识别：" + ex.Message;
            }
            return _version;
        }
        internal set => _version = value;
    }

    /// <summary>
    /// 版本的发布时间。
    /// </summary>
    public DateTime ReleaseTime => Version.ReleaseTime;

    /// <summary>
    /// 获取该版本的 JSON 路径。
    /// </summary>
    public string GetJsonPath()
    {
        string jsonPath = Path.Combine(PathVersion, Name + ".json");
        if (!File.Exists(jsonPath))
        {
            // 尝试寻找 JSON 文件
            jsonPath = Directory.EnumerateFiles(PathVersion, "*.json")
                .FirstOrDefault(path =>
                {
                    try
                    {
                        var candidate = JObject.Parse(File.ReadAllText(path));
                        return candidate.ContainsKey("mainClass") &&
                               candidate.ContainsKey("type") &&
                               candidate.ContainsKey("id");
                    }
                    catch { return false; }
                });

            if (jsonPath is null)
                throw new FileNotFoundException($"未找到版本 JSON 文件：{Path.Combine(PathVersion, Name + ".json")}");

            Debug.WriteLine($"未找到同名版本 JSON，自动换用 {jsonPath}");
        }
        return jsonPath;
    }

    /// <summary>
    /// 该版本的 Json 文本。
    /// </summary>
    public string JsonText
    {
        get
        {
            if (_jsonText is null)
            {
                string jsonPath = GetJsonPath();
                _jsonText = File.ReadAllText(jsonPath);

                // 快速检查 JSON 是否以 { 开头、} 结尾
                string trimmed = _jsonText.Trim();
                if (!trimmed.StartsWith('{') || !trimmed.EndsWith('}'))
                {
                    // 如果读取失败可能是文件被临时占用，延时重试
                    Thread.Sleep(2000);
                    _jsonText = File.ReadAllText(jsonPath);
                    trimmed = _jsonText.Trim();
                    if (!trimmed.StartsWith('{') || !trimmed.EndsWith('}'))
                        throw new JsonReaderException($"版本 JSON 文件格式无效: {jsonPath}");
                }
            }
            return _jsonText;
        }
        internal set => _jsonText = value;
    }

    /// <summary>
    /// 该版本的 Json 对象。
    /// </summary>
    public JObject JsonObject
    {
        get
        {
            if (_jsonObject is null)
            {
                try
                {
                    ReadLocalJson();
                    MergeInherits();
                }
                catch (Exception ex)
                {
                    _jsonObject = null;
                    _inheritName = null;
                    throw new InvalidOperationException($"初始化版本 JSON 失败 ({Name})", ex);
                }
            }
            return _jsonObject!;
        }
        internal set => _jsonObject = value;
    }

    /// <summary>
    /// 是否为 HMCL 格式 JSON。
    /// </summary>
    public bool IsHmclFormatJson => _isHmclFormatJson;

    /// <summary>
    /// 版本 jar 中的 version.json 文件对象。
    /// </summary>
    public JObject? JsonVersion
    {
        get
        {
            if (_jsonVersion is null)
            {
                string jarPath = Path.Combine(PathVersion, Name + ".jar");
                if (File.Exists(jarPath))
                {
                    try
                    {
                        using var archive = ZipFile.OpenRead(jarPath);
                        var entry = archive.GetEntry("version.json");
                        if (entry is not null)
                        {
                            using var stream = entry.Open();
                            using var reader = new StreamReader(stream);
                            _jsonVersion = JObject.Parse(reader.ReadToEnd());
                        }
                    }
                    catch (Exception ex)
                    {
                        Debug.WriteLine($"从版本 jar 中读取 version.json 失败: {ex.Message}");
                    }
                }
            }
            return _jsonVersion;
        }
    }

    /// <summary>
    /// 该版本的依赖版本。若无依赖版本则为空字符串。
    /// </summary>
    public string InheritName
    {
        get
        {
            if (_inheritName is null)
            {
                _inheritName = JsonObject["inheritsFrom"]?.ToString() ?? "";

                // 旧版 LiteLoader 没有 Inherits，需要手动判断
                if (JsonText.Contains("liteloader", StringComparison.OrdinalIgnoreCase) &&
                    Version.VanillaName != Name &&
                    !JsonText.Contains("logging"))
                {
                    string jar = JsonObject["jar"]?.ToString() ?? Version.VanillaName;
                    if (jar == Version.VanillaName) _inheritName = Version.VanillaName;
                }

                // HMCL 版本无继承
                if (_isHmclFormatJson) _inheritName = "";
            }
            return _inheritName;
        }
    }

    /// <summary>
    /// 获取完整的继承链（从当前版本到最基础版本）。
    /// </summary>
    public IEnumerable<string> GetInheritanceChain()
    {
        _ = JsonObject;
        return _parents.AsReadOnly();
    }

    /// <summary>
    /// 获取展开后的完整库列表（包含继承链的所有库）。
    /// </summary>
    public JArray GetMergedLibraries()
    {
        return JsonObject["libraries"]?.DeepClone() as JArray ?? new JArray();
    }

    private void MergeHmclPatches()
    {
        if (_jsonObject?["patches"] is not JArray patches) return;

        var subjsons = patches.OfType<JObject>()
            .OrderBy(p => int.TryParse(p["priority"]?.ToString() ?? "0", out int pr) ? pr : 0)
            .ToList();

        JObject? merged = null;
        foreach (var subjson in subjsons)
        {
            string? id = subjson["id"]?.ToString();
            if (id is null)
            {
                Debug.WriteLine("存在为空的 HMCL 分支项");
                continue;
            }

            Debug.WriteLine($"合并 HMCL 分支项：{id}");
            if (merged is not null)
                merged.Merge(subjson, new JsonMergeSettings { MergeArrayHandling = MergeArrayHandling.Union });
            else
                merged = subjson;
        }

        if (merged is not null)
        {
            _jsonObject = merged;
            _jsonObject["id"] = Name;
            _jsonObject.Remove("inheritsFrom");
        }
    }

    private readonly List<string> _parents = new();
    private string VersionsDirectory => Path.GetDirectoryName(Path.TrimEndingDirectorySeparator(PathVersion))!;

    private void ReadLocalJson()
    {
        _jsonObject = JObject.Parse(JsonText);
        _isHmclFormatJson = _jsonObject.ContainsKey("patches") && !_jsonObject.ContainsKey("time");
        if (_isHmclFormatJson) MergeHmclPatches();
    }

    private void MergeInherits()
    {
        _parents.Clear();
        var visited = new HashSet<string>(StringComparer.OrdinalIgnoreCase) { Name };
        var current = this;
        var settings = new JsonMergeSettings { MergeArrayHandling = MergeArrayHandling.Union };
        // 先读取本层，不触发父实例的递归合并，确保整个链共用一个 visited。
        while (current.InheritName is { Length: > 0 } parent)
        {
            if (parent is "." or ".." || parent.Contains('/') || parent.Contains('\\') || Path.IsPathRooted(parent))
                throw new InvalidDataException($"无效的父版本名：{parent}");
            if (!visited.Add(parent)) throw new InvalidDataException($"循环继承：{parent}");
            _parents.Add(parent);
            current = new McInstance(Path.Combine(VersionsDirectory, parent), _basePath);
            current.ReadLocalJson();
            var libraries = _jsonObject!["libraries"]?.DeepClone() as JArray ?? new JArray();
            if (current._jsonObject!["libraries"] is JArray inherited) libraries.Merge(inherited, settings);
            var merged = (JObject)current._jsonObject.DeepClone();
            merged.Merge(_jsonObject, settings);
            merged["libraries"] = libraries;
            _jsonObject = merged;
        }
    }

    /// <summary>
    /// 检查 Minecraft 版本，若检查通过 State 则为 Original 且返回 True。
    /// </summary>
    public bool Check()
    {
        // 检查文件夹
        if (!Directory.Exists(PathVersion))
        {
            State = McInstanceState.Error;
            Info = $"未找到版本 {Name}";
            return false;
        }

        // 确认 Json 可用性
        try
        {
            if (JsonObject["mainClass"] is null)
                throw new InvalidOperationException("版本 JSON 中没有 mainClass 项！");
        }
        catch (Exception ex)
        {
            Debug.WriteLine($"版本 JSON 可用性检查失败 ({PathVersion}): {ex.Message}");
            _jsonText = "";
            _jsonObject = null;
            Info = ex.Message;
            State = McInstanceState.Error;
            return false;
        }

        // 检查版本号获取
        try
        {
            if (string.IsNullOrEmpty(Version.VanillaName))
                throw new InvalidOperationException("无法获取版本号，结果为空");
        }
        catch (Exception ex)
        {
            Debug.WriteLine($"版本号获取失败 ({Name}): {ex.Message}");
            State = McInstanceState.Error;
            Info = "版本号获取失败：" + ex.Message;
            return false;
        }

        // 检查依赖版本
        try
        {
            if (!string.IsNullOrEmpty(InheritName))
            {
                string inheritJsonPath = Path.Combine(
                    VersionsDirectory,
                    InheritName,
                    InheritName + ".json");

                if (!File.Exists(inheritJsonPath))
                {
                    State = McInstanceState.Error;
                    Info = $"需要安装 {InheritName} 作为前置版本";
                    return false;
                }
            }
        }
        catch (Exception ex)
        {
            Debug.WriteLine($"依赖版本检查出错 ({Name}): {ex.Message}");
            State = McInstanceState.Error;
            Info = "未知错误：" + ex.Message;
            return false;
        }

        State = McInstanceState.Original;
        return true;
    }

    /// <summary>
    /// 加载 Minecraft 版本的详细信息。
    /// </summary>
    public McInstance Load()
    {
        try
        {
            if (!Check()) goto ExitDataLoad;

            // 确定版本分类
            DetermineState();

            ExitDataLoad:
            // 确定版本图标
            DetermineLogo();

            // 确定版本描述
            RefreshInfo();

            _isLoaded = true;
        }
        catch (Exception ex)
        {
            Info = ex.Message;
            Logo = "Blocks/RedstoneBlock.png";
            State = McInstanceState.Error;
            Debug.WriteLine($"加载版本失败 ({Name}): {ex.Message}");
            _isLoaded = true;
        }
        return this;
    }

    private void DetermineState()
    {
        switch (Version.VanillaName)
        {
            case "Unknown":
                State = McInstanceState.Error;
                break;
            case "Old":
                State = McInstanceState.Old;
                break;
            default:
                // 愚人节与快照版本
                if (Version.IsFool)
                    State = McInstanceState.Fool;
                else if (Version.IsSnapshot)
                    State = McInstanceState.Snapshot;

                // Mod Loader 判断
                if (Version.HasOptiFine)
                    State = McInstanceState.OptiFine;

                if (Version.ModLoaders.HasFlag(ModLoaders.LiteLoader))
                    State = McInstanceState.LiteLoader;

                if (Version.ModLoaders.HasFlag(ModLoaders.Fabric))
                    State = McInstanceState.Fabric;
                else if (Version.ModLoaders.HasFlag(ModLoaders.Forge))
                    State = McInstanceState.Forge;
                else if (Version.ModLoaders.HasFlag(ModLoaders.NeoForge))
                    State = McInstanceState.NeoForge;
                else if (Version.ModLoaders.HasFlag(ModLoaders.Paper))
                    State = McInstanceState.Paper;
                else if (Version.ModLoaders.HasFlag(ModLoaders.Purpur))
                    State = McInstanceState.Purpur;
                else if (Version.ModLoaders.HasFlag(ModLoaders.Mohist))
                    State = McInstanceState.Mohist;
                break;
        }
    }

    private void DetermineLogo()
    {
        // 这里简化处理，实际应该从配置读取
        Logo = State switch
        {
            McInstanceState.Original => "Blocks/Grass.png",
            McInstanceState.Snapshot => "Blocks/CommandBlock.png",
            McInstanceState.Old => "Blocks/Cobblestone.png",
            McInstanceState.Forge => "Blocks/Anvil.png",
            McInstanceState.NeoForge => "Blocks/NetheriteBlock.png",
            McInstanceState.Fabric => "Blocks/WhiteWool.png",
            McInstanceState.OptiFine => "Blocks/GrassPath.png",
            McInstanceState.LiteLoader => "Blocks/Egg.png",
            McInstanceState.Fool => "Blocks/GoldBlock.png",
            McInstanceState.Paper => "Blocks/Paper.png",
            McInstanceState.Purpur => "Blocks/PurpurBlock.png",
            McInstanceState.Mohist => "Blocks/EnchantingTable.png",
            _ => "Blocks/RedstoneBlock.png"
        };
    }

    /// <summary>
    /// 根据当前组件信息刷新版本描述。
    /// </summary>
    public void RefreshInfo()
    {
        var modLoaderInfo = new List<string>();

        if (Version.ModLoaders.HasFlag(ModLoaders.Forge))
            modLoaderInfo.Add($"Forge {Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.Forge, "")}");
        if (Version.ModLoaders.HasFlag(ModLoaders.NeoForge))
            modLoaderInfo.Add($"NeoForge {Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.NeoForge, "")}");
        if (Version.ModLoaders.HasFlag(ModLoaders.Fabric))
            modLoaderInfo.Add($"Fabric {Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.Fabric, "")}");
        if (Version.HasOptiFine)
            modLoaderInfo.Add($"OptiFine {Version.OptiFine?.Replace("-", " ").Replace("_", " ")}");
        if (Version.ModLoaders.HasFlag(ModLoaders.LiteLoader))
            modLoaderInfo.Add("LiteLoader");
        if (Version.ModLoaders.HasFlag(ModLoaders.Paper))
            modLoaderInfo.Add($"Paper {Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.Paper, "")}");
        if (Version.ModLoaders.HasFlag(ModLoaders.Purpur))
            modLoaderInfo.Add($"Purpur {Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.Purpur, "")}");
        if (Version.ModLoaders.HasFlag(ModLoaders.Mohist))
            modLoaderInfo.Add($"Mohist {Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.Mohist, "")}");

        string baseInfo = State switch
        {
            McInstanceState.Snapshot when Version.VanillaName.Contains("pre", StringComparison.OrdinalIgnoreCase) => $"预发布版 {Version.VanillaName}",
            McInstanceState.Snapshot when Version.VanillaName.Contains("rc", StringComparison.OrdinalIgnoreCase) => $"发布候选 {Version.VanillaName}",
            McInstanceState.Snapshot when Version.VanillaName.Contains("experimental", StringComparison.OrdinalIgnoreCase) => $"实验性快照 {Version.VanillaName}",
            McInstanceState.Snapshot when Version.VanillaName == "pending" => "实验性快照",
            McInstanceState.Snapshot => Version.Reliable ? $"快照版 {Version.VanillaName.Replace("-snapshot", "")}" : "快照版",
            McInstanceState.Original => Version.Reliable ? $"正式版 {Version.VanillaName}" : "正式版",
            McInstanceState.Old => "远古版本",
            McInstanceState.Fool => $"愚人节版本 {Version.VanillaName}",
            McInstanceState.Error => Info,
            _ => "未知版本"
        };

        Info = modLoaderInfo.Count > 0 ? $"{baseInfo}, {string.Join(", ", modLoaderInfo)}" : baseInfo;
    }

    /// <summary>
    /// 获取对版本信息的简短描述。
    /// </summary>
    public string GetDisplayName() => Info;

    /// <summary>
    /// 从版本名称或版本文件夹路径初始化实例。
    /// </summary>
    /// <param name="nameOrFullPath">版本名称或完整路径</param>
    /// <param name="basePath">Minecraft 根目录</param>
    public McInstance(string nameOrFullPath, string? basePath = null)
    {
        _basePath = (basePath ?? Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData) + Path.DirectorySeparatorChar + ".minecraft" + Path.DirectorySeparatorChar)
            .TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar) + Path.DirectorySeparatorChar;

        if (nameOrFullPath.Contains(Path.DirectorySeparatorChar) || nameOrFullPath.Contains(Path.AltDirectorySeparatorChar))
        {
            PathVersion = nameOrFullPath.TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar) + Path.DirectorySeparatorChar;
        }
        else
        {
            PathVersion = Path.Combine(_basePath, "versions", nameOrFullPath)
                .TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar) + Path.DirectorySeparatorChar;
        }

        PathIndie = DetermineIndiePath();
    }

    private string DetermineIndiePath()
    {
        // 简化版：暂时返回基础路径，实际应根据配置决定是否隔离
        return _basePath;
    }

    public override bool Equals(object? obj)
    {
        return obj is McInstance other && PathVersion.Equals(other.PathVersion, StringComparison.OrdinalIgnoreCase);
    }

    public override int GetHashCode() => PathVersion.GetHashCode();

    public static bool operator ==(McInstance? a, McInstance? b)
    {
        if (a is null && b is null) return true;
        if (a is null || b is null) return false;
        return a.PathVersion.Equals(b.PathVersion, StringComparison.OrdinalIgnoreCase);
    }

    public static bool operator !=(McInstance? a, McInstance? b) => !(a == b);
}