using System.Diagnostics;
using System.IO.Compression;
using System.Text.RegularExpressions;
using Newtonsoft.Json;
using Newtonsoft.Json.Linq;
using PCL.Server.Core.Download;
using PCL.Server.Core.Java;
using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.Launch;

/// <summary>
/// 启动参数构建结果
/// </summary>
public record LaunchArguments(
    string JavaExecutable,
    IReadOnlyList<string> JvmArgs,
    IReadOnlyList<string> GameArgs,
    string WorkingDirectory,
    IReadOnlyDictionary<string, string> EnvironmentVariables);

/// <summary>
/// 原生库解压信息
/// </summary>
public record NativeLibrary(
    string SourcePath,
    string TargetPath,
    string ExtractPath);

/// <summary>
/// 启动参数构建器
/// </summary>
public class LaunchArgumentBuilder
{
    private readonly McInstance _instance;
    private readonly JavaInstallation _java;
    private readonly LaunchOptions _options;
    private readonly McLoginResult _loginResult;

    public LaunchArgumentBuilder(McInstance instance, JavaInstallation java, LaunchOptions options, McLoginResult loginResult)
    {
        _instance = instance;
        _java = java;
        _options = options;
        _loginResult = loginResult;
    }

    /// <summary>
    /// 构建完整的启动参数
    /// </summary>
    public LaunchArguments Build()
    {
        var jvmArgs = new List<string>();
        var gameArgs = new List<string>();
        var envVars = new Dictionary<string, string>();

        // 1. JVM 参数
        jvmArgs.AddRange(BuildJvmArguments());

        // 2. 原生库路径
        string nativesDir = ExtractNatives();
        if (!jvmArgs.Any(a => a.StartsWith("-Djava.library.path=", StringComparison.Ordinal)))
            jvmArgs.Add($"-Djava.library.path={nativesDir}");
        if (!jvmArgs.Any(a => a is "-cp" or "-classpath" or "--class-path"))
            jvmArgs.AddRange(["-cp", GetClasspath()]);

        // 3. 主类
        string mainClass = _instance.JsonObject["mainClass"]?.ToString() ?? "net.minecraft.client.main.Main";

        jvmArgs.Add(mainClass);

        // 4. 游戏参数
        gameArgs.AddRange(BuildGameArguments());

        // 显式版本参数优先，只为没有参数模板的实例提供默认值。
        if (gameArgs.Count == 0) gameArgs.AddRange(BuildAuthArguments());

        // 6. 额外参数
        if (_options.ExtraGameArgs.Any())
            gameArgs.AddRange(_options.ExtraGameArgs);

        // 7. 服务器 IP (如果指定)
        if (!string.IsNullOrEmpty(_options.ServerIp))
        {
            gameArgs.Add("--server");
            gameArgs.Add(_options.ServerIp);
            if (_options.ServerPort > 0)
            {
                gameArgs.Add("--port");
                gameArgs.Add(_options.ServerPort.ToString());
            }
        }

        return new LaunchArguments(
            JavaExecutable: _java.ExecutablePath,
            JvmArgs: jvmArgs,
            GameArgs: gameArgs,
            WorkingDirectory: _instance.PathIndie,
            EnvironmentVariables: envVars);
    }

    private IEnumerable<string> BuildJvmArguments()
    {
        var args = new List<string>();

        // 内存设置
        if (_options.MaxMemory > 0)
            args.Add($"-Xmx{_options.MaxMemory}M");
        if (_options.MinMemory > 0)
            args.Add($"-Xms{_options.MinMemory}M");

        // GC 设置
        if (_options.UseZGC) args.Add("-XX:+UseZGC");
        else if (_options.UseG1GC) args.Add("-XX:+UseG1GC");

        // 模块系统 (Java 9+)
        if (_java.Version != null && _java.Version.Major >= 9)
        {
            args.Add("--add-modules=ALL-SYSTEM");
            args.Add("--add-exports=java.base/sun.security.util=ALL-UNNAMED");
            args.Add("--add-opens=java.base/java.lang=ALL-UNNAMED");
            args.Add("--add-opens=java.base/java.io=ALL-UNNAMED");
            args.Add("--add-opens=java.base/java.nio=ALL-UNNAMED");
            args.Add("--add-opens=java.base/java.util=ALL-UNNAMED");
        }

        // 代理设置
        if (!string.IsNullOrEmpty(_options.ProxyHost))
        {
            args.Add($"-Dhttp.proxyHost={_options.ProxyHost}");
            args.Add($"-Dhttps.proxyHost={_options.ProxyHost}");
            if (_options.ProxyPort > 0)
            {
                args.Add($"-Dhttp.proxyPort={_options.ProxyPort}");
                args.Add($"-Dhttps.proxyPort={_options.ProxyPort}");
            }
        }

        // 自定义 JVM 参数
        if (_options.CustomJvmArgs.Any())
            args.AddRange(_options.CustomJvmArgs.Select(ReplaceVariables));

        // 版本 JSON 中的 JVM 参数
        if (_instance.JsonObject["arguments"]?["jvm"] is JArray jvmArray)
            args.AddRange(ExpandArguments(jvmArray));

        return args;
    }

    private IEnumerable<string> ExpandArguments(JArray arguments)
    {
        foreach (var token in arguments)
        {
            var value = token;
            if (token is JObject conditional)
            {
                if (!CheckRules(conditional["rules"])) continue;
                value = conditional["value"] ?? conditional["values"]
                    ?? throw new InvalidDataException("条件参数缺少 value");
            }
            if (value is JArray array)
            {
                foreach (var item in array) yield return ReplaceVariables(item.ToString());
            }
            else yield return ReplaceVariables(value.ToString());
        }
    }

    private IEnumerable<string> BuildGameArguments()
    {
        if (_instance.JsonObject["arguments"]?["game"] is JArray gameArray)
            return ExpandArguments(gameArray);
        return ParseOldFormatArgs((string?)_instance.JsonObject["minecraftArguments"] ?? "");
    }

    private IEnumerable<string> BuildAuthArguments()
    {
        var args = new List<string>
        {
            "--username", _loginResult.Name,
            "--uuid", _loginResult.Uuid,
            "--accessToken", _loginResult.AccessToken,
            "--clientToken", _loginResult.ClientToken,
            "--version", _instance.Name,
            "--gameDir", _instance.PathIndie,
            "--assetsDir", Path.Combine(_instance.PathIndie, "assets"),
            "--assetIndex", GetAssetIndexId()
        };

        if (!string.IsNullOrEmpty(_loginResult.ProfileJson))
        {
            args.Add("--userProperties");
            args.Add("{}"); // 简化处理
        }

        return args;
    }

    private string ReplaceVariables(string arg)
    {
        if (arg.Contains("${classpath}", StringComparison.Ordinal)) arg = arg.Replace("${classpath}", GetClasspath());
        return arg
            .Replace("${natives_directory}", Path.Combine(_instance.PathVersion, $"{_instance.Name}-natives"))
            .Replace("${launcher_name}", "PCL.Server")
            .Replace("${launcher_version}", "1.0.0")
            .Replace("${classpath_separator}", Path.PathSeparator.ToString())
            .Replace("${user_type}", _loginResult.Type)
            .Replace("${clientid}", _loginResult.ClientId)
            .Replace("${library_directory}", Path.Combine(_instance.PathIndie, "libraries"))
            .Replace("${version_name}", _instance.Name)
            .Replace("${version_type}", _instance.JsonObject["type"]?.ToString() ?? "release")
            .Replace("${user_name}", _loginResult.Name)
            .Replace("${user_uuid}", _loginResult.Uuid)
            .Replace("${access_token}", _loginResult.AccessToken)
            .Replace("${client_token}", _loginResult.ClientToken)
            .Replace("${game_directory}", _instance.PathIndie)
            .Replace("${assets_root}", Path.Combine(_instance.PathIndie, "assets"))
            .Replace("${assets_index_name}", GetAssetIndexId())
            .Replace("${auth_player_name}", _loginResult.Name)
            .Replace("${auth_uuid}", _loginResult.Uuid)
            .Replace("${auth_access_token}", _loginResult.AccessToken)
            .Replace("${auth_session}", _loginResult.AccessToken)
            .Replace("${auth_xuid}", _loginResult.Xuid)
            .Replace("${user_properties}", "{}")
            .Replace("${version}", _instance.Name);
    }

    private string GetClasspath()
    {
        var paths = new List<string>
        {
            Path.Combine(_instance.PathVersion, _instance.Name + ".jar")
        };

        // 添加库
        var libraries = _instance.GetMergedLibraries();
        foreach (var lib in libraries)
        {
            if (!CheckRules(lib["rules"])) continue;
            string? path = ResolveLibraryPath(lib);
            if (path is not null) paths.Add(path);
        }

        return string.Join(Path.PathSeparator, paths);
    }

    private string? ResolveLibraryPath(JToken lib)
    {
        if ((string?)lib["downloads"]?["artifact"]?["path"] is { Length: > 0 } artifactPath)
        {
            var path = Path.Combine(_instance.PathIndie, "libraries", artifactPath);
            return File.Exists(path) ? path : null;
        }
        string? name = lib["name"]?.ToString();
        if (string.IsNullOrEmpty(name)) return null;

        // 解析 Maven 坐标: group:artifact:version[:classifier]
        var parts = name.Split(':');
        if (parts.Length < 3) return null;

        string group = parts[0];
        string artifact = parts[1];
        string version = parts[2];
        string? classifier = parts.Length > 3 ? parts[3] : null;

        string groupPath = group.Replace('.', Path.DirectorySeparatorChar);
        string fileName = $"{artifact}-{version}{(!string.IsNullOrEmpty(classifier) ? "-" + classifier : "")}.jar";

        string libPath = Path.Combine(_instance.PathIndie, "libraries", groupPath, artifact, version, fileName);

        return File.Exists(libPath) ? libPath : null;
    }

    private static string OsName => OperatingSystem.IsWindows() ? "windows" :
        OperatingSystem.IsMacOS() ? "osx" : OperatingSystem.IsLinux() ? "linux" : "unknown";

    private string JavaArch => _java.Architecture?.ToLowerInvariant() switch
    {
        "amd64" or "x64" or "x86_64" => "x86_64",
        "arm64" or "aarch64" => "arm64",
        "x86" or "i386" => "x86",
        _ => RuntimeInformation.ProcessArchitecture == Architecture.X64 ? "x86_64" :
            RuntimeInformation.ProcessArchitecture.ToString().ToLowerInvariant()
    };

    private string GetAssetIndexId()
    {
        return _instance.JsonObject["assetIndex"]?["id"]?.ToString()
            ?? _instance.JsonObject["assets"]?.ToString()
            ?? "legacy";
    }

    private IEnumerable<string> ParseOldFormatArgs(string args)
    {
        // 简单的参数解析，处理引号
        var result = new List<string>();
        var current = new System.Text.StringBuilder();
        bool inQuotes = false;

        for (int i = 0; i < args.Length; i++)
        {
            char c = args[i];
            if (c == '"')
            {
                inQuotes = !inQuotes;
            }
            else if (c == ' ' && !inQuotes)
            {
                if (current.Length > 0)
                {
                    result.Add(current.ToString());
                    current.Clear();
                }
            }
            else
            {
                current.Append(c);
            }
        }
        if (current.Length > 0) result.Add(current.ToString());

        return result.Select(ReplaceVariables);
    }

    private bool CheckRules(JToken? rules)
    {
        if (rules is null) return true;
        bool allowed = false;

        foreach (var rule in rules.OfType<JObject>())
        {
            string action = rule["action"]?.ToString() ?? "allow";
            JObject? os = rule["os"] as JObject;

            bool match = true;
            if (os is not null)
            {
                string? name = os["name"]?.ToString();
                string? version = os["version"]?.ToString();
                string? arch = os["arch"]?.ToString();

                if (name is not null)
                {
                    match &= name.Equals(OsName, StringComparison.OrdinalIgnoreCase);
                }
                if (version is not null)
                {
                    match &= Regex.IsMatch(Environment.OSVersion.Version.ToString(), version,
                        RegexOptions.CultureInvariant, TimeSpan.FromMilliseconds(250));
                }
                if (arch is not null)
                {
                    match &= arch.Equals(JavaArch, StringComparison.OrdinalIgnoreCase);
                }
            }

            if (rule["features"] is JObject features)
                match &= features.Properties().All(p => _options.Features.GetValueOrDefault(p.Name) == (bool)p.Value);
            if (match) allowed = action == "allow";
        }
        return allowed; // 有规则时默认拒绝，以最后一条匹配规则为准
    }

    private string ExtractNatives()
    {
        string nativesDir = Path.Combine(_instance.PathVersion, $"{_instance.Name}-natives");
        Directory.CreateDirectory(nativesDir);

        var libraries = _instance.GetMergedLibraries();
        foreach (var lib in libraries)
        {
            if (!CheckRules(lib["rules"])) continue;
            var osClassifier = lib["natives"] is JObject mappings
                ? (string?)mappings[OsName] : "natives-" + (OsName == "osx" ? "macos" : OsName);
            if (osClassifier == null) continue;
            osClassifier = osClassifier.Replace("${arch}", JavaArch.Contains("64") ? "64" : "32");
            if (lib["downloads"]?["classifiers"] is JObject classifiers &&
                classifiers[osClassifier] is JObject nativeInfo)
            {
                string? path = nativeInfo["path"]?.ToString();
                if (!string.IsNullOrEmpty(path))
                {
                    string fullPath = ChildPath(Path.Combine(_instance.PathIndie, "libraries"), path);
                    var exclusions = lib["extract"]?["exclude"]?.ToObject<string[]>() ?? [];
                    ExtractZip(fullPath, nativesDir, exclusions);
                }
            }
        }

        return nativesDir;
    }

    private static string ChildPath(string root, string relative)
    {
        relative = relative.Replace('\\', '/');
        if (Path.IsPathRooted(relative) || relative.Contains(':') || relative.Split('/').Contains(".."))
            throw new InvalidDataException($"无效的库文件路径：{relative}");
        return Path.GetFullPath(Path.Combine(root, relative));
    }

    private static void ExtractZip(string zipPath, string targetDir, string[] exclusions)
    {
        using var archive = System.IO.Compression.ZipFile.OpenRead(zipPath);
        foreach (var entry in archive.Entries)
        {
            if (string.IsNullOrEmpty(entry.Name)) continue; // 目录

            if (exclusions.Any(prefix => entry.FullName.StartsWith(prefix, StringComparison.Ordinal))) continue;
            string targetPath = ChildPath(targetDir, entry.FullName);
            Directory.CreateDirectory(Path.GetDirectoryName(targetPath)!);

            // 避免覆盖已存在的较新文件
            if (File.Exists(targetPath))
            {
                var existingInfo = new FileInfo(targetPath);
                if (existingInfo.LastWriteTimeUtc >= entry.LastWriteTime.UtcDateTime)
                    continue;
            }

            entry.ExtractToFile(targetPath, true);
        }
    }
}

/// <summary>
/// 启动选项
/// </summary>
public class LaunchOptions
{
    public int MaxMemory { get; set; } = 2048;
    public int MinMemory { get; set; } = 512;
    public bool UseG1GC { get; set; } = true;
    public bool UseZGC { get; set; } = false;
    public string? ProxyHost { get; set; }
    public int ProxyPort { get; set; }
    public Dictionary<string, bool> Features { get; } = new();
    public List<string> CustomJvmArgs { get; set; } = new();
    public List<string> ExtraGameArgs { get; set; } = new();
    public string? ServerIp { get; set; }
    public int ServerPort { get; set; }
    public string? SaveBatchPath { get; set; }
}

/// <summary>
/// 登录结果
/// </summary>
public record McLoginResult(
    string Name,
    string Uuid,
    string AccessToken,
    string ClientToken,
    string Type,
    string ProfileJson = "",
    string ClientId = "",
    string Xuid = "");