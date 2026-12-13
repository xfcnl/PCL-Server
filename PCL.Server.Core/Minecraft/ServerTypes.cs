using System.Text.Json.Serialization;

namespace PCL.Server.Core.Minecraft;

/// <summary>
/// 服务器类型枚举
/// </summary>
[System.Text.Json.Serialization.JsonConverter(typeof(JsonStringEnumConverter))]
public enum ServerType
{
    Vanilla,
    Paper,
    Purpur,
    Fabric,
    Forge,
    NeoForge,
    Mohist,
    Spigot,
    Folia,
    Sponge,
    Custom
}

/// <summary>
/// 服务器版本信息
/// </summary>
public record ServerVersionInfo(
    string Version,
    string Build,
    string DownloadUrl,
    string? ChangelogUrl = null,
    DateTime? ReleaseDate = null,
    bool IsRecommended = false,
    bool IsLatest = false);

/// <summary>
/// 服务器类型元数据
/// </summary>
public record ServerTypeMetadata(
    ServerType Type,
    string Name,
    string Description,
    string WebsiteUrl,
    string ApiUrl,
    bool SupportsPlugins,
    bool SupportsMods,
    string[] SupportedMcVersions);

/// <summary>
/// 预定义的服务器类型元数据
/// </summary>
public static class ServerTypes
{
    public static readonly IReadOnlyDictionary<ServerType, ServerTypeMetadata> Metadata = new Dictionary<ServerType, ServerTypeMetadata>
    {
        [ServerType.Vanilla] = new(
            ServerType.Vanilla,
            "Vanilla",
            "原版 Minecraft 服务器，无任何修改",
            "https://minecraft.net",
            "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json",
            false, false,
            new[] { "1.7.10", "1.8.9", "1.9.4", "1.10.2", "1.11.2", "1.12.2", "1.13.2", "1.14.4", "1.15.2", "1.16.5", "1.17.1", "1.18.2", "1.19.4", "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1", "1.21.2", "1.21.3", "1.21.4" }),

        [ServerType.Paper] = new(
            ServerType.Paper,
            "Paper",
            "高性能 Spigot 分支，修复了大量漏洞和性能问题",
            "https://papermc.io",
            "https://fill.papermc.io/v3/projects/paper",
            true, false,
            new[] { "1.8.8", "1.9.4", "1.10.2", "1.11.2", "1.12.2", "1.13.2", "1.14.4", "1.15.2", "1.16.5", "1.17.1", "1.18.2", "1.19.4", "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1", "1.21.2", "1.21.3", "1.21.4" }),

        [ServerType.Purpur] = new(
            ServerType.Purpur,
            "Purpur",
            "基于 Paper 的优化版本，提供更多配置选项和性能优化",
            "https://purpur.pl3x.net",
            "https://api.purpurmc.org/v2/purpur",
            true, false,
            new[] { "1.14.4", "1.15.2", "1.16.5", "1.17.1", "1.18.2", "1.19.4", "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1", "1.21.2", "1.21.3", "1.21.4" }),

        [ServerType.Fabric] = new(
            ServerType.Fabric,
            "Fabric",
            "轻量级模组加载器，模块化设计",
            "https://fabricmc.net",
            "https://meta.fabricmc.net/v2/versions",
            false, true,
            new[] { "1.14.4", "1.15.2", "1.16.5", "1.17.1", "1.18.2", "1.19.4", "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1", "1.21.2", "1.21.3", "1.21.4" }),

        [ServerType.Forge] = new(
            ServerType.Forge,
            "Forge",
            "最经典的模组加载器，生态最丰富",
            "https://files.minecraftforge.net",
            "https://bmclapi2.bangbang93.com/forge/minecraft",
            false, true,
            new[] { "1.7.10", "1.8.9", "1.9.4", "1.10.2", "1.11.2", "1.12.2", "1.13.2", "1.14.4", "1.15.2", "1.16.5", "1.17.1", "1.18.2", "1.19.4", "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1" }),

        [ServerType.NeoForge] = new(
            ServerType.NeoForge,
            "NeoForge",
            "Forge 的社区维护分支，支持 1.20.1+",
            "https://neoforged.net",
            "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge",
            false, true,
            new[] { "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1", "1.21.2", "1.21.3", "1.21.4" }),

        [ServerType.Mohist] = new(
            ServerType.Mohist,
            "Mohist",
            "Forge + Paper 混合端，同时支持插件和模组",
            "https://mohistmc.com",
            "https://api.mohistmc.com/project/mohist/versions",
            true, true,
            new[] { "1.12.2", "1.16.5", "1.18.2", "1.19.4", "1.20.1", "1.20.4" }),

        [ServerType.Spigot] = new(
            ServerType.Spigot,
            "Spigot",
            "Bukkit API 的高性能实现，插件生态丰富",
            "https://spigotmc.org",
            "https://hub.spigotmc.org/nexus/content/repositories/snapshots/org/spigotmc/spigot",
            true, false,
            new[] { "1.8.8", "1.9.4", "1.10.2", "1.11.2", "1.12.2", "1.13.2", "1.14.4", "1.15.2", "1.16.5", "1.17.1", "1.18.2", "1.19.4", "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1" }),

        [ServerType.Folia] = new(
            ServerType.Folia,
            "Folia",
            "Paper 的多线程分支，支持区域化多线程",
            "https://folia.papermc.io",
            "https://fill.papermc.io/v3/projects/folia",
            true, false,
            new[] { "1.18.2", "1.19.4", "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1", "1.21.2", "1.21.3", "1.21.4" }),

        [ServerType.Sponge] = new(
            ServerType.Sponge,
            "Sponge",
            "模组化服务器平台，支持 Sponge 插件和 Forge 模组",
            "https://spongepowered.org",
            "https://repo.spongepowered.org/maven/org/spongepowered",
            true, true,
            new[] { "1.12.2", "1.16.5" })
    };

    public static ServerTypeMetadata GetMetadata(ServerType type) => Metadata.TryGetValue(type, out var meta) ? meta : new ServerTypeMetadata(type, type.ToString(), "", "", "", false, false, []);

    public static bool SupportsPlugins(ServerType type) => GetMetadata(type).SupportsPlugins;
    public static bool SupportsMods(ServerType type) => GetMetadata(type).SupportsMods;
}