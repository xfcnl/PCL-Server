using System.ComponentModel.DataAnnotations;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Web.Models;

public record ServerDto(
    string Id,
    string Name,
    ServerType Type,
    string McVersion,
    string Build,
    int MaxMemory,
    int MinMemory,
    string JvmArgs,
    string JavaPath,
    ServerStatus Status,
    DateTime? LastStarted,
    DateTime? LastStopped);

public record ServerVersionDto(
    string Version,
    string Build,
    string DisplayName,
    string DownloadUrl,
    DateTime? ReleaseDate,
    bool IsRecommended,
    bool IsLatest,
    string? ChangelogUrl,
    Dictionary<string, string>? Metadata);

public record ServerTypeMetadataDto(
    ServerType Type,
    string Name,
    string Description,
    string WebsiteUrl,
    string ApiUrl,
    bool SupportsPlugins,
    bool SupportsMods,
    string[] SupportedMcVersions);

public record CreateServerRequest(
    [Required] string Name,
    [Required] ServerType Type,
    [Required] string McVersion,
    string Build = "latest",
    int MaxMemory = 2048,
    int MinMemory = 512,
    string JvmArgs = "",
    string JavaPath = "");

public record UpdateServerRequest(
    string? Name,
    ServerType? Type,
    string? McVersion,
    string? Build,
    int? MaxMemory,
    int? MinMemory,
    string? JvmArgs,
    string? JavaPath);

public record ServerActionResponse(bool Success, string Message, ServerDto? Server = null);

public record ConsoleMessageDto(string Timestamp, string Level, string Message);

public record SendCommandRequest([Required] string Command);

public record BackupDto(
    string Id,
    string ServerId,
    string Name,
    DateTime CreatedAt,
    long Size,
    BackupType Type,
    string Description);

public record CreateBackupRequest(
    [Required] string Name,
    BackupType Type = BackupType.Full,
    string Description = "");

public record PluginModDto(
    string Id,
    string ServerId,
    string Name,
    string Version,
    PluginModType Type,
    bool Enabled,
    string FilePath);

public record AddPluginModRequest(
    [Required] string Name,
    [Required] PluginModType Type,
    [Required] string FilePath,
    bool Enabled = true);

public record DownloadServerRequest(
    [Required] ServerType Type,
    [Required] string McVersion,
    [Required] string Build,
    [Required] string TargetPath);

public record InstallServerRequest(
    [Required] ServerType Type,
    [Required] string McVersion,
    [Required] string Build,
    [Required] string TargetDir);

public record InstallResultDto(bool Success, string ServerJarPath, string? ErrorMessage = null);

public record LaunchArgumentsDto(
    string MainClass,
    string[] JvmArgs,
    string[] ProgramArgs,
    Dictionary<string, string> EnvironmentVariables,
    string WorkingDirectory);

public enum ServerStatus
{
    Stopped,
    Starting,
    Running,
    Stopping,
    Error
}

public enum BackupType
{
    Full,
    Incremental,
    WorldOnly,
    ConfigOnly
}

public enum PluginModType
{
    Plugin,
    Mod,
    Datapack,
    ResourcePack
}