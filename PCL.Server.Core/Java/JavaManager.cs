using System.Diagnostics;
using System.Text.Json;
using System.Text.RegularExpressions;
using PCL.Server.Core.Download;
using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.Java;

/// <summary>
/// Java 管理器
/// </summary>
public class JavaManager
{
    private readonly string _basePath;
    private readonly HttpClient _httpClient;
    private readonly List<JavaInstallation> _javaList = new();
    private readonly HashSet<string> _removedJavaPaths = new(StringComparer.OrdinalIgnoreCase);
    private JavaInstallation? _forcedJava;

    public IReadOnlyList<JavaInstallation> JavaList => _javaList.AsReadOnly();
    public JavaInstallation? ForcedJava => _forcedJava;

    public event Action? JavaListChanged;

    public JavaManager(string? basePath = null, HttpClient? httpClient = null)
    {
        _basePath = basePath ?? AppContext.BaseDirectory;
        _httpClient = httpClient ?? new HttpClient();
        LoadConfig();
    }

    /// <summary>
    /// 初始化 Java 列表，如果没有则自动搜索
    /// </summary>
    public async Task InitializeAsync(CancellationToken cancellationToken = default)
    {
        if (_javaList.Any())
        {
            // 验证现有列表
            await ValidateAllAsync(cancellationToken);
            return;
        }

        await RefreshListAsync(cancellationToken);
    }

    /// <summary>
    /// 刷新 Java 列表（搜索系统中所有 Java）
    /// </summary>
    public async Task RefreshListAsync(CancellationToken cancellationToken = default)
    {
        var found = await SearchJavaAsync(cancellationToken);
        _javaList.Clear();
        _javaList.AddRange(found);
        SaveConfig();
        JavaListChanged?.Invoke();
    }

    /// <summary>
    /// 搜索系统中的 Java 安装
    /// </summary>
    public async Task<List<JavaInstallation>> SearchJavaAsync(CancellationToken cancellationToken = default)
    {
        var results = new ConcurrentBag<JavaInstallation>();
        var searchPaths = GetSearchPaths();

        var tasks = searchPaths.Select(path => Task.Run(() => SearchInPath(path, results, cancellationToken), cancellationToken));
        await Task.WhenAll(tasks);

        var sorted = results
            .Where(j => j.IsValid)
            .DistinctBy(j => j.Path, StringComparer.OrdinalIgnoreCase)
            .OrderByDescending(j => j.Version?.Major ?? 0)
            .ThenByDescending(j => j.Version?.Minor ?? 0)
            .ToList();

        return sorted;
    }

    private IEnumerable<string> GetSearchPaths()
    {
        var paths = new HashSet<string>(StringComparer.OrdinalIgnoreCase);

        // 1. JAVA_HOME
        if (!string.IsNullOrEmpty(Environment.GetEnvironmentVariable("JAVA_HOME")))
            paths.Add(Environment.GetEnvironmentVariable("JAVA_HOME")!);

        // 2. PATH 中的 java
        var pathVar = Environment.GetEnvironmentVariable("PATH") ?? "";
        foreach (var dir in pathVar.Split(Path.PathSeparator))
        {
            try
            {
                var javaExe = OperatingSystem.IsWindows() ? "java.exe" : "java";
                var fullPath = Path.Combine(dir, javaExe);
                if (File.Exists(fullPath))
                {
                    paths.Add(Path.GetDirectoryName(Path.GetDirectoryName(fullPath)!)!);
                }
            }
            catch { }
        }

        // 3. 常见安装位置
        if (OperatingSystem.IsWindows())
        {
            string[] commonPaths =
            [
                @"C:\Program Files\Java",
                @"C:\Program Files (x86)\Java",
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "Java"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86), "Java"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Programs", "Eclipse Adoptium"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Programs", "Microsoft", "jdk"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), "Microsoft", "Windows", "Start Menu", "Programs", "Java"),
            ];
            foreach (var p in commonPaths)
                if (Directory.Exists(p)) paths.Add(p);
        }
        else if (OperatingSystem.IsLinux())
        {
            string[] commonPaths =
            [
                "/usr/lib/jvm",
                "/usr/java",
                "/opt/java",
                "/usr/lib64/jvm",
            ];
            foreach (var p in commonPaths)
                if (Directory.Exists(p)) paths.Add(p);
        }
        else if (OperatingSystem.IsMacOS())
        {
            string[] commonPaths =
            [
                "/Library/Java/JavaVirtualMachines",
                "/System/Library/Java/JavaVirtualMachines",
                "/usr/libexec/java_home",
            ];
            foreach (var p in commonPaths)
                if (Directory.Exists(p)) paths.Add(p);
        }

        // 4. Minecraft 版本文件夹下的 runtime
        string mcRuntime = Path.Combine(_basePath, "runtime");
        if (Directory.Exists(mcRuntime)) paths.Add(mcRuntime);

        return paths.Where(Directory.Exists).Distinct();
    }

    private void SearchInPath(string rootPath, ConcurrentBag<JavaInstallation> results, CancellationToken cancellationToken)
    {
        try
        {
            var dirs = Directory.EnumerateDirectories(rootPath, "*", SearchOption.AllDirectories)
                .Where(d => !d.Contains(".pcl_removed", StringComparison.OrdinalIgnoreCase));

            foreach (var dir in dirs)
            {
                cancellationToken.ThrowIfCancellationRequested();

                if (_removedJavaPaths.Contains(dir)) continue;

                var javaExe = OperatingSystem.IsWindows() ? "java.exe" : "java";
                var exePath = Path.Combine(dir, "bin", javaExe);
                if (!File.Exists(exePath)) continue;

                var java = new JavaInstallation { Path = dir };
                if (CheckJavaAsync(java, cancellationToken).GetAwaiter().GetResult())
                {
                    results.Add(java);
                }
            }
        }
        catch (OperationCanceledException) { throw; }
        catch { }
    }

    /// <summary>
    /// 验证 Java 是否可用并获取版本信息
    /// </summary>
    public async Task<bool> CheckJavaAsync(JavaInstallation java, CancellationToken cancellationToken = default)
    {
        try
        {
            var psi = new ProcessStartInfo
            {
                FileName = java.ExecutablePath,
                Arguments = "-version",
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                UseShellExecute = false,
                CreateNoWindow = true,
                StandardOutputEncoding = System.Text.Encoding.UTF8,
                StandardErrorEncoding = System.Text.Encoding.UTF8
            };

            using var process = Process.Start(psi);
            if (process is null) return false;

            // 配置加载时也会同步调用本方法，不能等待被占用的 UI 上下文。
            var stdout = process.StandardOutput.ReadToEndAsync(cancellationToken);
            var stderr = process.StandardError.ReadToEndAsync(cancellationToken);
            await process.WaitForExitAsync(cancellationToken).ConfigureAwait(false);
            string output = await stderr.ConfigureAwait(false) + "\n" + await stdout.ConfigureAwait(false);

            if (process.ExitCode != 0) return false;

            // 解析版本输出
            // 示例: openjdk version "21.0.2" 2024-01-16
            // 或: java version "1.8.0_381"
            var versionMatch = Regex.Match(output, @"version\s+""([^""]+)""");
            if (!versionMatch.Success) return false;

            string versionStr = versionMatch.Groups[1].Value;
            java.Version = ParseJavaVersion(versionStr);
            java.Vendor = DetectVendor(output);
            java.Architecture = DetectArchitecture(output);
            java.IsValid = true;
            java.LastChecked = DateTime.UtcNow;

            return true;
        }
        catch { return false; }
    }

    private static Version ParseJavaVersion(string versionStr)
    {
        // 处理 1.8.0_381 -> 8.0.381
        // 处理 11.0.2 -> 11.0.2
        // 处理 21.0.2+13 -> 21.0.2
        versionStr = versionStr.Split('+')[0].Split('-')[0];
        if (Regex.Match(versionStr, @"^(\d+)u(\d+)$") is { Success: true } update)
            return new Version(int.Parse(update.Groups[1].Value), 0, int.Parse(update.Groups[2].Value));
        var parts = versionStr.Split(new[] { '.', '_' }, StringSplitOptions.RemoveEmptyEntries);

        if (parts.Length >= 3 && parts[0] == "1")
        {
            // 旧版本格式 1.8.0_381
            return new Version(int.Parse(parts[1]), int.Parse(parts[2]), parts.Length > 3 ? int.Parse(parts[3]) : 0);
        }
        else
        {
            // 新版本格式 11.0.2, 21.0.2
            int major = int.Parse(parts[0]);
            int minor = parts.Length > 1 ? int.Parse(parts[1]) : 0;
            int build = parts.Length > 2 ? int.Parse(parts[2]) : 0;
            return new Version(major, minor, build);
        }
    }

    private static string DetectVendor(string output)
    {
        output = output.ToLowerInvariant();
        if (output.Contains("oracle")) return "Oracle";
        if (output.Contains("openjdk") || output.Contains("adoptium") || output.Contains("temurin")) return "Eclipse Adoptium";
        if (output.Contains("amazon") || output.Contains("corretto")) return "Amazon Corretto";
        if (output.Contains("microsoft")) return "Microsoft";
        if (output.Contains("azul") || output.Contains("zulu")) return "Azul Zulu";
        if (output.Contains("bellsoft") || output.Contains("liberica")) return "BellSoft Liberica";
        if (output.Contains("sap") || output.Contains("sapmachine")) return "SAP";
        return "Unknown";
    }

    private static string DetectArchitecture(string output)
    {
        output = output.ToLowerInvariant();
        if (output.Contains("64-bit") || output.Contains("x86_64") || output.Contains("aarch64")) return "64-bit";
        if (output.Contains("32-bit") || output.Contains("x86") && !output.Contains("x86_64")) return "32-bit";
        return Environment.Is64BitProcess ? "64-bit" : "32-bit";
    }

    /// <summary>
    /// 验证列表中所有 Java
    /// </summary>
    public async Task ValidateAllAsync(CancellationToken cancellationToken = default)
    {
        var valid = new List<JavaInstallation>();
        foreach (var java in _javaList)
        {
            cancellationToken.ThrowIfCancellationRequested();
            if (await CheckJavaAsync(java, cancellationToken))
                valid.Add(java);
        }
        _javaList.Clear();
        _javaList.AddRange(valid);
        SaveConfig();
        JavaListChanged?.Invoke();
    }

    /// <summary>
    /// 根据版本范围选择最合适的 Java
    /// </summary>
    public JavaInstallation? SelectJava(JavaVersionRange range, string? recommendedComponent = null)
    {
        // 优先使用强制指定的 Java
        if (_forcedJava is not null && range.Contains(_forcedJava.Version!))
            return _forcedJava;

        // 从列表中选择
        foreach (var java in _javaList)
        {
            if (java.Version is not null && range.Contains(java.Version))
            {
                if (recommendedComponent is not null && java.Vendor?.Contains(recommendedComponent, StringComparison.OrdinalIgnoreCase) == true)
                    return java;
                return java;
            }
        }
        return null;
    }

    /// <summary>
    /// 为 Minecraft 实例选择 Java
    /// </summary>
    public JavaInstallation? SelectJavaForInstance(McInstance instance, bool tryFixOrHint = false)
    {
        var (range, recommendedComponent) = GetJavaRequirement(instance);
        return SelectJava(range, recommendedComponent);
    }

    /// <summary>
    /// 分析 Minecraft 实例的 Java 版本要求
    /// </summary>
    public (JavaVersionRange Range, string? RecommendedComponent) GetJavaRequirement(McInstance instance)
    {
        var range = JavaVersionRange.All;
        string? recommendedComponent = null;

        // 版本设置强制指定
        // 这里简化处理，实际应从实例配置读取

        // 根据 Minecraft 版本确定要求
        var vanilla = instance.Version.Vanilla;
        bool isSnapshot = instance.Version.IsSnapshot;
        bool hasOptiFine = instance.Version.HasOptiFine;
        var modLoaders = instance.Version.ModLoaders;

        // 现代版本 (2024.04+ / 1.20.5+ / 26.x+)
        if ((!instance.Version.Valid && instance.ReleaseTime >= new DateTime(2024, 4, 2)) ||
            (instance.Version.Valid && vanilla >= new Version(20, 0, 5)))
        {
            range = range.Intersect(JavaVersionRange.AtLeast(new Version(21, 0)));
        }
        // 1.18 pre2+ (2021.11.16+)
        else if ((!instance.Version.Valid && instance.ReleaseTime >= new DateTime(2021, 11, 16)) ||
                 (instance.Version.Valid && vanilla.Major >= 18))
        {
            range = range.Intersect(JavaVersionRange.AtLeast(new Version(17, 0)));
        }
        // 1.17+ (2021.05.11+)
        else if ((!instance.Version.Valid && instance.ReleaseTime >= new DateTime(2021, 5, 11)) ||
                 (instance.Version.Valid && vanilla.Major >= 17))
        {
            range = range.Intersect(JavaVersionRange.AtLeast(new Version(16, 0)));
        }
        // 1.12+
        else if (instance.ReleaseTime.Year >= 2017)
        {
            range = range.Intersect(JavaVersionRange.AtLeast(new Version(8, 0)));
        }
        // 1.5.2-
        else if (instance.ReleaseTime <= new DateTime(2013, 5, 1) && instance.ReleaseTime.Year >= 2001)
        {
            range = range.Intersect(JavaVersionRange.LessThan(new Version(9, 0)));
        }

        // Mojang 官方要求的 Java 版本 (1.20.5+)
        if (instance.JsonObject?["javaVersion"]?["majorVersion"] is JToken mjToken &&
            mjToken.Type == JTokenType.Integer)
        {
            int mj = mjToken.Value<int>();
            if (mj >= 22)
            {
                range = range.Intersect(JavaVersionRange.AtLeast(new Version(mj, 0)));
                recommendedComponent = instance.JsonObject?["javaVersion"]?["component"]?.ToString() ??
                                      instance.JsonVersion?["java_component"]?.ToString();
            }
        }

        // OptiFine 限制
        if (hasOptiFine && instance.Version.Valid)
        {
            if (vanilla.Major < 7)
                range = range.Intersect(JavaVersionRange.LessThan(new Version(9, 0)));
            else if (vanilla.Major >= 8 && vanilla.Major < 12)
                range = range.Intersect(JavaVersionRange.ClosedOpen(new Version(8, 0), new Version(9, 0)));
            else if (vanilla.Major == 12)
                range = range.Intersect(JavaVersionRange.LessThan(new Version(9, 0)));
        }

        // Forge 限制
        if (modLoaders.HasFlag(ModLoaders.Forge))
        {
            string? forgeVer = instance.Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.Forge);
            range = range.Intersect(ForgeConstraints(vanilla, forgeVer, hasOptiFine));
        }

        // NeoForge 限制
        if (modLoaders.HasFlag(ModLoaders.NeoForge))
        {
            string? neoVer = instance.Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.NeoForge);
            range = range.Intersect(NeoForgeConstraints(vanilla, neoVer));
        }

        // Fabric 限制
        if (modLoaders.HasFlag(ModLoaders.Fabric))
        {
            string? fabricVer = instance.Version.ModLoaderVersions.GetValueOrDefault(ModLoaders.Fabric);
            range = ApplyFabricConstraints(range, vanilla, fabricVer);
        }

        // LiteLoader 限制
        if (modLoaders.HasFlag(ModLoaders.LiteLoader))
        {
            range = range.Intersect(JavaVersionRange.LessThan(new Version(9, 0)));
        }

        return (range, recommendedComponent);
    }

    private static JavaVersionRange ForgeConstraints(Version vanilla, string? forgeVer, bool hasOptiFine)
    {
        if (vanilla >= new Version(6, 0, 1) && vanilla <= new Version(7, 0, 2))
        {
            // 1.6.1 - 1.7.2: 必须 Java 7
            return JavaVersionRange.ClosedOpen(new Version(7, 0), new Version(8, 0));
        }
        else if (vanilla.Major <= 12)
        {
            // <=1.12: Java 8
            return JavaVersionRange.LessThan(new Version(9, 0));
        }
        else if (vanilla.Major <= 14)
        {
            // 1.13 - 1.14: Java 8 - 10
            return JavaVersionRange.ClosedOpen(new Version(8, 0), new Version(11, 0));
        }
        else if (vanilla.Major == 15)
        {
            // 1.15: Java 8 - 15
            return JavaVersionRange.ClosedOpen(new Version(8, 0), new Version(16, 0));
        }
        else if (string.IsNullOrWhiteSpace(forgeVer))
        {
            return JavaVersionRange.All;
        }
        else if (CompareVersion(forgeVer, "34.0.0") >= 0 && CompareVersion(forgeVer, "36.2.25") <= 0)
        {
            // 1.16.3~5, Forge 34.0.0 ~ 36.2.25: 最高 Java 8u320
            return JavaVersionRange.AtMost(new Version(8, 0, 320));
        }
        else if (CompareVersion(forgeVer, "36.2.26") >= 0 && CompareVersion(forgeVer, "36.999999") < 0)
        {
            // 1.16.5, Forge 36.2.26+: 最高 Java 23
            return JavaVersionRange.LessThan(new Version(24, 0));
        }
        else if (CompareVersion(forgeVer, "37.0.0") >= 0 && CompareVersion(forgeVer, "37.0.79") <= 0)
        {
            // 1.17.1, Forge 37.0.0 ~ 37.0.79: 最高 Java 16
            return JavaVersionRange.LessThan(new Version(17, 0));
        }
        else if (vanilla.Major == 18 && hasOptiFine)
        {
            // 1.18 + OptiFine: 最高 Java 18
            return JavaVersionRange.LessThan(new Version(19, 0));
        }
        else if (CompareVersion(forgeVer, "45.0.21") >= 0 && CompareVersion(forgeVer, "45.0.65") <= 0)
        {
            // 1.19.4, Forge 45.0.21 ~ 45.0.65: 最高 Java 19
            return JavaVersionRange.LessThan(new Version(20, 0));
        }
        else if (CompareVersion(forgeVer, "45.0.66") >= 0 && CompareVersion(forgeVer, "47.4.8") <= 0)
        {
            // 1.19.4~1.20.1, Forge 45.0.66 ~ 47.4.8: 最高 Java 21
            return JavaVersionRange.LessThan(new Version(22, 0));
        }
        return JavaVersionRange.All;
    }

    private static JavaVersionRange NeoForgeConstraints(Version vanilla, string? neoVer)
    {
        if (vanilla == new Version(20, 0, 1) ||
            (CompareVersion(neoVer, "20.2.62-beta") <= 0 && !neoVer?.Contains("25w14craftmine") == true))
        {
            // 1.20.1, 以及 1.20.2 的 20.2.62-beta 之前: 最高 Java 21
            return JavaVersionRange.LessThan(new Version(22, 0));
        }
        return JavaVersionRange.All;
    }

    private static JavaVersionRange ApplyFabricConstraints(JavaVersionRange range, Version vanilla, string? fabricVer)
    {
        if (vanilla.Major >= 15 && vanilla.Major <= 16)
        {
            // 1.15 - 1.16: Java 8+
            range = range.Intersect(JavaVersionRange.AtLeast(new Version(8, 0)));
        }
        else if (vanilla.Major >= 18)
        {
            // 1.18+: Java 17+
            range = range.Intersect(JavaVersionRange.AtLeast(new Version(17, 0)));
        }

        if (fabricVer != "未知版本" && CompareVersion(fabricVer, "0.17.0") < 0)
        {
            // Fabric Loader 0.16.x 及更早: 不兼容 Java 25
            range = range.Intersect(JavaVersionRange.LessThan(new Version(25, 0)));
        }
        return range;
    }

    private static int CompareVersion(string? v1, string? v2)
    {
        if (string.IsNullOrEmpty(v1) || string.IsNullOrEmpty(v2)) return 0;
        try
        {
            var p1 = v1.Split(new[] { '.', '_', '-' }, StringSplitOptions.RemoveEmptyEntries)
                .Select(s => int.TryParse(Regex.Match(s, @"^\d+").Value, out int n) ? n : 0).ToArray();
            var p2 = v2.Split(new[] { '.', '_', '-' }, StringSplitOptions.RemoveEmptyEntries)
                .Select(s => int.TryParse(Regex.Match(s, @"^\d+").Value, out int n) ? n : 0).ToArray();

            int len = Math.Max(p1.Length, p2.Length);
            for (int i = 0; i < len; i++)
            {
                int n1 = i < p1.Length ? p1[i] : 0;
                int n2 = i < p2.Length ? p2[i] : 0;
                if (n1 != n2) return n1.CompareTo(n2);
            }
            return 0;
        }
        catch { return 0; }
    }

    /// <summary>
    /// 手动添加 Java
    /// </summary>
    public bool AddJava(string javaHomePath)
    {
        javaHomePath = Path.GetFullPath(javaHomePath);
        var java = new JavaInstallation { Path = javaHomePath };
        if (!CheckJavaAsync(java).GetAwaiter().GetResult())
            return false;

        _removedJavaPaths.Remove(javaHomePath);

        if (!_javaList.Any(j => j.Path.Equals(javaHomePath, StringComparison.OrdinalIgnoreCase)))
        {
            _javaList.Insert(0, java);
            SaveConfig();
            JavaListChanged?.Invoke();
        }
        return true;
    }

    /// <summary>
    /// 移除 Java
    /// </summary>
    public void RemoveJava(JavaInstallation java)
    {
        _javaList.Remove(java);
        _removedJavaPaths.Add(java.Path);
        if (_forcedJava?.Path.Equals(java.Path, StringComparison.OrdinalIgnoreCase) == true)
            _forcedJava = null;
        SaveConfig();
        JavaListChanged?.Invoke();
    }

    /// <summary>
    /// 设置强制使用的 Java
    /// </summary>
    public void SetForcedJava(JavaInstallation? java)
    {
        _forcedJava = java;
        SaveConfig();
        JavaListChanged?.Invoke();
    }

    /// <summary>
    /// 自动下载并安装 Java (从 Mojang 官方源)
    /// </summary>
    public async Task<JavaInstallation?> DownloadJavaAsync(JavaVersionRange range, string? recommendedComponent, CancellationToken cancellationToken = default)
    {
        // 获取 Mojang Java 列表
        string indexUrl = "https://piston-meta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json";
        string mirrorUrl = "https://bmclapi2.bangbang93.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json";

        string json;
        try
        {
            json = await _httpClient.GetStringAsync(indexUrl, cancellationToken);
        }
        catch (HttpRequestException)
        {
            try { json = await _httpClient.GetStringAsync(mirrorUrl, cancellationToken); }
            catch (HttpRequestException) { return null; }
        }

        using var index = JsonDocument.Parse(json);
        var platform = RuntimeInformation.OSArchitecture switch
        {
            Architecture.X64 when OperatingSystem.IsWindows() => "windows-x64",
            Architecture.X86 when OperatingSystem.IsWindows() => "windows-x86",
            Architecture.Arm64 when OperatingSystem.IsWindows() => "windows-arm64",
            Architecture.X64 when OperatingSystem.IsLinux() => "linux",
            Architecture.X86 when OperatingSystem.IsLinux() => "linux-i386",
            Architecture.X64 when OperatingSystem.IsMacOS() => "mac-os",
            Architecture.Arm64 when OperatingSystem.IsMacOS() => "mac-os-arm64",
            _ => null
        };
        if (platform == null || !index.RootElement.TryGetProperty(platform, out var components)) return null;

        var candidates = new List<JavaDownloadInfo>();

        foreach (var prop in components.EnumerateObject())
        {
            if (prop.Name == "minecraft-java-exe") continue; // 不是完整 Java

            var entry = prop.Value.EnumerateArray().FirstOrDefault();
            if (entry.ValueKind == JsonValueKind.Undefined) continue;

            string versionName = entry.GetProperty("version").GetProperty("name").GetString() ?? "";
            Version javaVer = ParseJavaVersion(versionName.Split('+')[0].Split('-')[0]);

            candidates.Add(new JavaDownloadInfo
            {
                ComponentName = prop.Name,
                JavaVersion = javaVer,
                Manifest = JObject.Parse(entry.GetRawText()),
                DownloadUrl = entry.GetProperty("manifest").GetProperty("url").GetString() ?? ""
            });
        }

        // 选择目标
        var target = candidates.Where(c => range.Contains(c.JavaVersion))
            .OrderByDescending(c => c.ComponentName == recommendedComponent)
            .ThenByDescending(c => c.JavaVersion).FirstOrDefault();

        if (target is null) return null;

        // 下载并安装
        return await InstallJavaFromManifestAsync(target, cancellationToken);
    }

    private async Task<JavaInstallation?> InstallJavaFromManifestAsync(JavaDownloadInfo info, CancellationToken cancellationToken)
    {
        string manifestJson;
        try
        {
            manifestJson = await _httpClient.GetStringAsync(info.DownloadUrl, cancellationToken);
        }
        catch (HttpRequestException) { return null; }

        var manifest = JObject.Parse(manifestJson);
        var files = manifest["files"] as JObject;
        if (files is null) return null;

        string installDir = Path.Combine(_basePath, "runtime", info.ComponentName);
        Directory.CreateDirectory(installDir);

        var downloadFiles = new List<NetFile>();
        var executables = new List<string>();

        foreach (var fileProp in files.Properties())
        {
            var fileInfo = fileProp.Value;
            var downloads = fileInfo["downloads"]?["raw"] as JObject;
            if (downloads is null) continue;

            string url = downloads["url"]?.ToString() ?? "";
            string sha1 = downloads["sha1"]?.ToString() ?? "";
            long size = downloads["size"]?.ToObject<long>() ?? -1;

            // 跳过已知的无意义文件
            if (sha1 is "12976a6c2b227cbac58969c1455444596c894656" or
                "c80e4bab46e34d02826eab226a4441d0970f2aba" or
                "84d2102ad171863db04e7ee22a259d1f6c5de4a5")
                continue;

            string localPath = Path.Combine(installDir, fileProp.Name);
            if ((bool?)fileInfo["executable"] == true) executables.Add(localPath);
            downloadFiles.Add(NetFile.FromPclSources(url, localPath, new FileChecker
            {
                ActualSize = size,
                Hash = sha1
            }));
        }

        // 下载文件
        cancellationToken.ThrowIfCancellationRequested();
        var loader = new LoaderDownload($"下载 Java {info.ComponentName}", downloadFiles, httpClient: _httpClient);
        loader.Start(downloadFiles);
        using var registration = cancellationToken.Register(loader.Cancel);
        await loader.WaitAsync();
        cancellationToken.ThrowIfCancellationRequested();
        if (loader.State != LoadState.Finished) return null;
        if (!OperatingSystem.IsWindows())
            foreach (var file in executables)
                File.SetUnixFileMode(file, File.GetUnixFileMode(file) | UnixFileMode.UserExecute);

        // 验证安装
        var javaExe = OperatingSystem.IsWindows() ? "java.exe" : "java";
        string exePath = Path.Combine(installDir, "bin", javaExe);
        if (!File.Exists(exePath))
        {
            // 尝试查找
            exePath = Directory.GetFiles(installDir, javaExe, SearchOption.AllDirectories).FirstOrDefault() ?? "";
        }

        if (!File.Exists(exePath)) return null;

        var java = new JavaInstallation { Path = Path.GetDirectoryName(Path.GetDirectoryName(exePath)!)! };
        if (await CheckJavaAsync(java, cancellationToken))
        {
            _javaList.Insert(0, java);
            SaveConfig();
            JavaListChanged?.Invoke();
            return java;
        }

        return null;
    }

    private void LoadConfig()
    {
        string configPath = Path.Combine(_basePath, "PCL", "java.json");
        if (!File.Exists(configPath)) return;

        try
        {
            var json = JObject.Parse(File.ReadAllText(configPath));

            if (json["list"] is JArray list)
            {
                foreach (var item in list.OfType<JObject>())
                {
                    string path = item["path"]?.ToString() ?? "";
                    if (!string.IsNullOrEmpty(path) && Directory.Exists(path))
                    {
                        var java = new JavaInstallation { Path = path };
                        if (CheckJavaAsync(java).GetAwaiter().GetResult())
                            _javaList.Add(java);
                    }
                }
            }

            if (json["removed"] is JArray removed)
            {
                foreach (var path in removed.Values<string>())
                    _removedJavaPaths.Add(path);
            }

            if (json["forced"] is JObject forced)
            {
                string path = forced["path"]?.ToString() ?? "";
                if (!string.IsNullOrEmpty(path))
                {
                    var java = _javaList.FirstOrDefault(j => j.Path.Equals(path, StringComparison.OrdinalIgnoreCase));
                    _forcedJava = java;
                }
            }
        }
        catch { }
    }

    private void SaveConfig()
    {
        string configDir = Path.Combine(_basePath, "PCL");
        Directory.CreateDirectory(configDir);

        var json = new JObject
        {
            ["list"] = new JArray(_javaList.Select(j => new JObject { ["path"] = j.Path })),
            ["removed"] = new JArray(_removedJavaPaths),
            ["forced"] = _forcedJava is not null ? new JObject { ["path"] = _forcedJava.Path } : JValue.CreateNull()
        };

        File.WriteAllText(Path.Combine(configDir, "java.json"), json.ToString(Formatting.Indented));
    }
}