namespace PCL.Server.Core.Minecraft;

/// <summary>
/// Mod Loader 标志位枚举，支持组合。
/// </summary>
[Flags]
public enum ModLoaders : ulong
{
    None = 0,
    Forge = 1UL << 0,
    Fabric = 1UL << 1,
    LiteLoader = 1UL << 2,
    OptiFine = 1UL << 3,
    NeoForge = 1UL << 4,
    Quilt = 1UL << 5,
    Mohist = 1UL << 6,
    Purpur = 1UL << 7,
    Paper = 1UL << 8,
    Spigot = 1UL << 9,
    Folia = 1UL << 10,
    Sponge = 1UL << 11,
    Custom = 1UL << 63
}