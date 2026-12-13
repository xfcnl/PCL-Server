using System.Text.Json.Serialization;
using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

/// <summary>
/// 服务器版本信息
/// </summary>
public record ServerVersion(
    string Version,           // Minecraft 版本，如 "1.20.4"
    string Build,             // 构建号/版本号，如 "1.20.4-47.1.99" 或 "388"
    string DisplayName,       // 显示名称
    string DownloadUrl,       // 下载 URL
    DateTime? ReleaseDate = null,
    bool IsRecommended = false,
    bool IsLatest = false,
    string? ChangelogUrl = null,
    Dictionary<string, string>? Metadata = null,
    long? Size = null, string? Sha256 = null, string? Sha1 = null);

/// <summary>
/// 下载信息
/// </summary>
public record DownloadInfo(
    string DownloadUrl,
    string FileName,
    long? FileSize = null,
    string? Sha256 = null,
    Dictionary<string, string>? ExtraFiles = null, string? Sha1 = null);

/// <summary>
/// 启动参数构建结果
/// </summary>
public record LaunchArguments(
    string MainClass,
    IReadOnlyList<string> JvmArgs,
    IReadOnlyList<string> ProgramArgs,
    IReadOnlyDictionary<string, string> EnvironmentVariables,
    string WorkingDirectory,
    IEnumerable<NativeLibrary>? NativeLibraries = null);

/// <summary>
/// 原生库信息
/// </summary>
public record NativeLibrary(
    string Name,
    string SourcePath,
    string ExtractPath);

/// <summary>
/// 服务器类型解析器接口
/// </summary>
public interface IServerTypeResolver
{
    /// <summary>
    /// 服务器类型
    /// </summary>
    ServerType Type { get; }

    /// <summary>
    /// 显示名称
    /// </summary>
    string DisplayName { get; }

    /// <summary>
    /// 支持的 Minecraft 版本列表
    /// </summary>
    IReadOnlyList<string> SupportedMcVersions { get; }
    Task<IReadOnlyList<string>> ListMcVersionsAsync(CancellationToken ct = default);

    /// <summary>
    /// 获取指定 MC 版本下可用的服务器版本列表
    /// </summary>
    Task<IReadOnlyList<ServerVersion>> ListVersionsAsync(string mcVersion, CancellationToken cancellationToken = default);

    /// <summary>
    /// 获取下载信息
    /// </summary>
    Task<DownloadInfo> GetDownloadAsync(ServerVersion version, CancellationToken cancellationToken = default);

    /// <summary>
    /// 构建启动参数
    /// </summary>
    Task<LaunchArguments> BuildLaunchArgsAsync(
        string serverJarPath,
        ServerInstanceConfig config,
        CancellationToken cancellationToken = default);

    /// <summary>
    /// 是否需要安装步骤（如 Forge/NeoForge 安装器）
    /// </summary>
    bool RequiresInstallation => false;

    /// <summary>
    /// 执行安装步骤（如果需要）
    /// </summary>
    Task<InstallResult> InstallAsync(string installerPath, string targetDir, string mcVersion, CancellationToken ct = default, string java = "java");
}

/// <summary>
/// 服务器实例配置
/// </summary>
public record ServerInstanceConfig(
    string Id,
    string Name,
    ServerType Type,
    string McVersion,
    string Build,
    int MaxMemory,
    int MinMemory,
    string JvmArgs,
    string JavaPath,
    string Directory,
    ServerProperties Properties,
    NetworkConfig Network,
    BackupConfig Backup,
    PluginModConfig Mods);

/// <summary>
/// 服务器属性配置
/// </summary>
public record ServerProperties(
    string ServerIp = "",
    int ServerPort = 25565,
    string Motd = "A Minecraft Server",
    int MaxPlayers = 20,
    bool OnlineMode = true,
    bool AllowFlight = false,
    string LevelName = "world",
    string Gamemode = "survival",
    string Difficulty = "normal",
    bool Hardcore = false,
    bool Pvp = true,
    bool SpawnAnimals = true,
    bool SpawnMonsters = true,
    bool SpawnNpcs = true,
    int ViewDistance = 10,
    int SimulationDistance = 10,
    bool EnableCommandBlock = false,
    bool EnableRcon = false,
    string RconPassword = "",
    int RconPort = 25575,
    bool ForceGamemode = false,
    bool EnableQuery = false,
    int QueryPort = 25565,
    Dictionary<string, string>? Extra = null);

/// <summary>
/// 网络配置
/// </summary>
public record NetworkConfig(
    int Port = 25565,
    int QueryPort = 25565,
    int RconPort = 25575,
    string BindAddress = "0.0.0.0");

/// <summary>
/// 备份配置
/// </summary>
public record BackupConfig(
    bool Enabled = false,
    string CronExpression = "0 3 * * *", // 每天凌晨 3 点
    int RetentionDays = 7,
    string[] Paths = null!);

/// <summary>
/// 插件/模组配置
/// </summary>
public record PluginModConfig(
    PluginModEntry[] Plugins = null!,
    PluginModEntry[] Mods = null!);

/// <summary>
/// 插件/模组条目
/// </summary>
public record PluginModEntry(
    string Name,
    string FileName,
    bool Enabled = true,
    string? SourceUrl = null,
    string? Version = null);

/// <summary>
/// 安装结果
/// </summary>
public record InstallResult(
    bool Success,
    string ServerJarPath,
    string? ErrorMessage = null);