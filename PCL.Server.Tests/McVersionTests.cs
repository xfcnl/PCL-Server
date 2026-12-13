using FluentAssertions;
using PCL.Server.Core.Minecraft;
using Xunit;

namespace PCL.Server.Tests;

public class McVersionTests
{
    [Theory]
    [InlineData("1.12.2", 12, 0, 2)]
    [InlineData("1.16.5", 16, 0, 5)]
    [InlineData("1.18.2", 18, 0, 2)]
    [InlineData("1.20.1", 20, 0, 1)]
    [InlineData("26.1", 26, 1, 0)]
    [InlineData("26.3.2", 26, 3, 2)]
    public void NameToVersion_StandardVersions_ReturnsCorrectVersion(string name, int major, int minor, int build)
    {
        var version = McVersion.NameToVersion(name);
        version.Major.Should().Be(major);
        version.Minor.Should().Be(minor);
        version.Build.Should().Be(build);
    }

    [Theory]
    // PCLCS/Minecraft/McVersion.cs：旧版补丁号存放于 Build，不参与 Drop 计算。
    [InlineData("1.12.2", 120)]
    [InlineData("1.16.5", 160)]
    [InlineData("1.18.2", 180)]
    [InlineData("1.20.1", 200)]
    [InlineData("1.20.4", 200)]
    [InlineData("16w01a", 209)]
    [InlineData("26.1-snapshot-1", 261)]
    [InlineData("26.1", 261)]
    [InlineData("26.3.2", 263)]
    public void VersionToDrop_ReturnsCorrectDrop(string name, int expectedDrop)
    {
        var drop = McVersion.VersionToDrop(name);
        drop.Should().Be(expectedDrop);
        new McVersion(name).Drop.Should().Be(expectedDrop);
    }

    [Theory]
    [InlineData(261, "26.1")]
    [InlineData(263, "26.3")]
    [InlineData(201, "1.20")]
    [InlineData(165, "1.16")]
    [InlineData(122, "1.12")]
    [InlineData(209, "1.20")]
    public void DropToVersion_ReturnsCorrectVersion(int drop, string expected)
    {
        var version = McVersion.DropToVersion(drop);
        version.Should().Be(expected);
    }

    [Theory]
    [InlineData("1.12.2", true)]
    [InlineData("1.20.1", true)]
    [InlineData("26.1", true)]
    [InlineData("26.3.2", true)]
    [InlineData("1.12.2-pre1", true)]
    [InlineData("1.12.2-rc1", true)]
    [InlineData("21w12a", false)] // 旧快照不是标准数字版本号
    [InlineData("invalid", false)]
    [InlineData("", false)]
    public void IsStandardFormat_WorksCorrectly(string version, bool expected)
    {
        McVersion.IsStandardFormat(version).Should().Be(expected);
    }

    [Theory]
    [InlineData("15w14a", true)]
    [InlineData("1.rv-pre1", true)]
    [InlineData("3d shareware v1.34", true)]
    [InlineData("20w14∞", true)]
    [InlineData("22w13oneblockatatime", true)]
    [InlineData("23w13a_or_b", true)]
    [InlineData("24w14potato", true)]
    [InlineData("25w14craftmine", true)]
    [InlineData("26w14a", true)]
    [InlineData("2.0", true)]
    [InlineData("1.12.2", false)]
    [InlineData("26.1", false)]
    public void IsFoolName_WorksCorrectly(string name, bool expected)
    {
        var version = new McVersion(name);
        version.IsFool.Should().Be(expected);
    }

    [Theory]
    [InlineData("1.12.2", false)]
    [InlineData("26.1", false)]
    [InlineData("1.12.2-pre1", true)]
    [InlineData("1.12.2-rc1", true)]
    [InlineData("1.12.2-snapshot", true)]
    [InlineData("21w12a", true)]
    [InlineData("1.17-experimental", true)]
    public void IsSnapshotName_WorksCorrectly(string name, bool expected)
    {
        var version = new McVersion(name);
        version.IsSnapshot.Should().Be(expected);
    }

    [Fact]
    public void ModLoaders_Flags_WorkCorrectly()
    {
        var version = new McVersion("1.20.1");
        version.ModLoaderVersions[ModLoaders.Forge] = "47.2.0";
        version.ModLoaderVersions[ModLoaders.Fabric] = "0.14.21";

        version.ModLoaders.Should().Be(ModLoaders.Forge | ModLoaders.Fabric);
        version.ModLoaders.HasFlag(ModLoaders.Forge).Should().BeTrue();
        version.ModLoaders.HasFlag(ModLoaders.Fabric).Should().BeTrue();
        version.ModLoaders.HasFlag(ModLoaders.NeoForge).Should().BeFalse();
    }

    [Fact]
    public void ForgelikeCode_ForgeVersion_ReturnsCorrectCode()
    {
        var version = new McVersion("1.20.1");
        version.ModLoaderVersions[ModLoaders.Forge] = "47.2.0";

        // 47 * 1000000 + 2 * 10000 + 0 = 47020000
        version.ForgelikeCode.Should().Be(47020000);
    }

    [Fact]
    public void ForgelikeCode_NeoForgeVersion_ReturnsCorrectCode()
    {
        var version = new McVersion("1.20.1");
        version.ModLoaderVersions[ModLoaders.NeoForge] = "20.4.30";

        // 20 * 1000000 + 4 * 10000 + 30 = 20040030
        version.ForgelikeCode.Should().Be(20040030);
    }

    [Fact]
    public void OptiFineCode_WorksCorrectly()
    {
        var version = new McVersion("1.20.1");
        version.OptiFine = "C8";

        // C=3, 8=8, 正式版=99
        // 3 * 100 + 8 = 308, * 100 = 30800, + 99 = 30899
        version.OptiFineCode.Should().Be(30899);
    }

    [Fact]
    public void McComponents_IsEquivalentTo_WorksCorrectly()
    {
        var c1 = new McComponents("1.20.1", new Dictionary<ModLoaders, string>
        {
            [ModLoaders.Forge] = "47.2.0"
        });

        var c2 = new McComponents("1.20.1", new Dictionary<ModLoaders, string>
        {
            [ModLoaders.Forge] = "47.2.0"
        });

        var c3 = new McComponents("1.20.1", new Dictionary<ModLoaders, string>
        {
            [ModLoaders.Forge] = "47.1.0"
        });

        c1.IsEquivalentTo(c2).Should().BeTrue();
        c1.IsEquivalentTo(c3).Should().BeFalse();
    }
}