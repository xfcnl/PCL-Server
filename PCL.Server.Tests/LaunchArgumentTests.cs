using FluentAssertions;
using PCL.Server.Core.Launch;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.Java;
using Xunit;

namespace PCL.Server.Tests;

public class LaunchArgumentTests
{
    [Fact]
    public void LaunchOptions_DefaultValues_AreCorrect()
    {
        var options = new LaunchOptions();
        options.MaxMemory.Should().Be(2048);
        options.MinMemory.Should().Be(512);
        options.UseG1GC.Should().BeTrue();
        options.UseZGC.Should().BeFalse();
        options.CustomJvmArgs.Should().BeEmpty();
        options.ExtraGameArgs.Should().BeEmpty();
    }

    [Fact]
    public void LaunchArguments_Record_WorksCorrectly()
    {
        var args = new LaunchArguments(
            JavaExecutable: "/usr/bin/java",
            JvmArgs: new[] { "-Xmx2G", "-Xms1G" },
            GameArgs: new[] { "--username", "test" },
            WorkingDirectory: "/home/user/.minecraft",
            EnvironmentVariables: new Dictionary<string, string> { ["VAR"] = "value" });

        args.JavaExecutable.Should().Be("/usr/bin/java");
        args.JvmArgs.Should().HaveCount(2);
        args.GameArgs.Should().HaveCount(2);
        args.WorkingDirectory.Should().Be("/home/user/.minecraft");
        args.EnvironmentVariables.Should().ContainKey("VAR");
    }

    [Fact]
    public void McLoginResult_Record_WorksCorrectly()
    {
        var login = new McLoginResult(
            Name: "TestUser",
            Uuid: "12345678-1234-1234-1234-123456789012",
            AccessToken: "token123",
            ClientToken: "client123",
            Type: "Microsoft",
            ProfileJson: "{}");

        login.Name.Should().Be("TestUser");
        login.Uuid.Should().Be("12345678-1234-1234-1234-123456789012");
        login.AccessToken.Should().Be("token123");
        login.Type.Should().Be("Microsoft");
    }
}