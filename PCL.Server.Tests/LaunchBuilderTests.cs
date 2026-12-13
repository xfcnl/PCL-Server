using System.IO.Compression;
using Newtonsoft.Json.Linq;
using PCL.Server.Core.Java;
using PCL.Server.Core.Launch;
using PCL.Server.Core.Minecraft;
using Xunit;

namespace PCL.Server.Tests;

public sealed class LaunchBuilderTests : IDisposable
{
    private readonly DirectoryInfo _root = Directory.CreateTempSubdirectory("pcl launch ");
    private readonly LaunchOptions _options = new();
    public void Dispose() => _root.Delete(true);

    private LaunchArguments Build(JObject json)
    {
        var dir = _root.CreateSubdirectory(Path.Combine("versions", "demo"));
        File.WriteAllText(Path.Combine(dir.FullName, "demo.json"), json.ToString());
        var instance = new McInstance("demo", _root.FullName);
        var java = new JavaInstallation { Path = _root.FullName, Version = new Version(21, 0), Architecture = "x64" };
        return new LaunchArgumentBuilder(instance, java, _options, new McLoginResult("Test User", "id", "", "", "msa")).Build();
    }

    [Fact]
    public void ModernArgumentsRespectOrderingRulesAndBoundaries()
    {
        _options.Features["custom"] = true;
        _options.UseZGC = true;
        var result = Build(JObject.Parse("""
            {"mainClass":"demo.Main", "arguments":{
              "jvm":["-cp","${classpath}","-Djava.library.path=${natives_directory}",
                {"rules":[{"action":"allow","os":{"arch":"x86_64"}}],"value":"-Darch=64"},
                {"rules":[{"action":"allow"},{"action":"disallow"}],"value":"-Ddisabled"}],
              "game":["--username","${auth_player_name}",
                {"rules":[{"action":"allow","features":{"custom":true}}],"value":["--type","${user_type}"]},
                {"rules":[{"action":"allow","features":{"is_demo_user":true}}],"value":"--demo"}]
            }}
            """));
        Assert.Equal("demo.Main", result.JvmArgs.Last());
        Assert.Contains("-XX:+UseZGC", result.JvmArgs);
        Assert.DoesNotContain("-XX:+UseG1GC", result.JvmArgs);
        Assert.Contains("-Darch=64", result.JvmArgs);
        Assert.DoesNotContain("-Ddisabled", result.JvmArgs);
        Assert.Single(result.JvmArgs.Where(a => a.StartsWith("-Djava.library.path=")));
        Assert.Single(result.JvmArgs.Where(a => a == "-cp"));
        Assert.Contains(Path.Combine(_root.FullName, "versions", "demo", "demo.jar"), result.JvmArgs);
        Assert.Equal(new[] { "--username", "Test User", "--type", "msa" }, result.GameArgs);
    }

    [Fact]
    public void LegacyArgumentsKeepQuotedValuesAndHaveFallbackClasspath()
    {
        var result = Build(new JObject { ["minecraftArguments"] = "--name ${auth_player_name} --title \"two words\"" });
        Assert.Equal(new[] { "--name", "Test User", "--title", "two words" }, result.GameArgs);
        Assert.Contains("-cp", result.JvmArgs);
        Assert.Equal("net.minecraft.client.main.Main", result.JvmArgs.Last());
    }

    [Fact]
    public void NativeClassifierIsExtractedWithoutReplacingClasspathArtifact()
    {
        var libs = _root.CreateSubdirectory("libraries");
        var artifact = Path.Combine(libs.FullName, "api.jar");
        File.WriteAllText(artifact, "api");
        using (var zip = ZipFile.Open(Path.Combine(libs.FullName, "native.jar"), ZipArchiveMode.Create))
        {
            zip.CreateEntry("META-INF/skip");
            using var writer = new StreamWriter(zip.CreateEntry("bin/native.test").Open());
            writer.Write("native");
        }
        var result = Build(JObject.Parse("""
            {"libraries":[{
              "natives":{"windows":"test-${arch}","linux":"test-${arch}","osx":"test-${arch}"},
              "downloads":{"artifact":{"path":"api.jar"},"classifiers":{"test-64":{"path":"native.jar"}}},
              "extract":{"exclude":["META-INF/"]}
            }]}
            """));
        var dir = Path.Combine(_root.FullName, "versions", "demo", "demo-natives");
        Assert.Equal("native", File.ReadAllText(Path.Combine(dir, "bin", "native.test")));
        Assert.False(Directory.Exists(Path.Combine(dir, "META-INF")));
        Assert.Contains(result.JvmArgs, arg => arg.Split(Path.PathSeparator).Contains(artifact));
        Assert.DoesNotContain(result.JvmArgs, arg => arg.Contains("native.jar"));
    }
}
