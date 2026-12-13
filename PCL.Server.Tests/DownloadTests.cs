using FluentAssertions;
using PCL.Server.Core.Download;
using Xunit;
using System.IO;
using System.Security.Cryptography;
using System.Text;

namespace PCL.Server.Tests;

public class DownloadTests
{
    [Fact]
    public void NetFile_WithSingleUrl_CreatesCorrectly()
    {
        var file = new NetFile("https://example.com/file.jar", "/tmp/file.jar");
        file.Sources.Should().HaveCount(1);
        file.Sources[0].Url.Should().Be("https://example.com/file.jar");
        file.LocalPath.Should().Be("/tmp/file.jar");
        file.LocalName.Should().Be("file.jar");
    }

    [Fact]
    public void NetFile_WithMultipleUrls_CreatesCorrectly()
    {
        var urls = new[] { "https://primary.com/file.jar", "https://mirror.com/file.jar" };
        var file = new NetFile(urls, "/tmp/file.jar");
        file.Sources.Should().HaveCount(2);
    }

    [Fact]
    public void NetFile_WithDownloadSources_CreatesCorrectly()
    {
        var sources = new List<DownloadSource>
        {
            new("https://primary.com/file.jar", 0, "Primary"),
            new("https://mirror.com/file.jar", 1, "Mirror")
        };
        var file = new NetFile(sources, "/tmp/file.jar");
        file.Sources.Should().HaveCount(2);
        file.Sources[0].Priority.Should().Be(0);
        file.Sources[1].Priority.Should().Be(1);
    }

    [Fact]
    public void NetFile_GetOrderedUrls_ReturnsSortedByPriority()
    {
        var sources = new List<DownloadSource>
        {
            new("https://mirror.com/file.jar", 1, "Mirror"),
            new("https://primary.com/file.jar", 0, "Primary")
        };
        var file = new NetFile(sources, "/tmp/file.jar");
        var ordered = file.GetOrderedUrls().ToList();
        ordered[0].Should().Be("https://primary.com/file.jar");
        ordered[1].Should().Be("https://mirror.com/file.jar");
    }

    [Fact]
    public void NetFile_WithMirrors_CreatesCorrectly()
    {
        var file = NetFile.WithMirrors("https://primary.com/file.jar", "https://mirror.com/file.jar", "/tmp/file.jar");
        file.Sources.Should().HaveCount(2);
        file.Sources[0].Name.Should().Be("Primary");
        file.Sources[1].Name.Should().Be("Mirror");
    }

    [Fact]
    public void NetFile_FromPclSources_ReplacesDomains()
    {
        var file = NetFile.FromPclSources("https://piston-meta.mojang.com/v1/file.jar", "/tmp/file.jar");
        var urls = file.GetOrderedUrls().ToList();
        urls.Should().Contain("https://piston-meta.mojang.com/v1/file.jar");
        urls.Should().Contain("https://bmclapi2.bangbang93.com/v1/file.jar");
    }

    [Fact]
    public void FileChecker_Check_FileNotExists_ReturnsError()
    {
        var checker = new FileChecker { MinSize = 100 };
        var result = checker.Check("/nonexistent/file.jar");
        result.Should().Be("文件不存在");
    }

    [Fact]
    public void FileChecker_Check_SizeMismatch_ReturnsError()
    {
        var tempFile = Path.GetTempFileName();
        try
        {
            File.WriteAllText(tempFile, "small");
            var checker = new FileChecker { MinSize = 100, ActualSize = 200 };
            var result = checker.Check(tempFile);
            result.Should().NotBeNull();
            result.Should().Contain("大小");
        }
        finally
        {
            File.Delete(tempFile);
        }
    }

    [Fact]
    public void FileChecker_Check_HashMismatch_ReturnsError()
    {
        var tempFile = Path.GetTempFileName();
        try
        {
            File.WriteAllText(tempFile, "test content");
            var checker = new FileChecker { Hash = "wronghash" };
            var result = checker.Check(tempFile);
            result.Should().NotBeNull();
            result.Should().Contain("SHA1 校验失败");
        }
        finally
        {
            File.Delete(tempFile);
        }
    }

    [Fact]
    public void FileChecker_Check_HashMatch_ReturnsNull()
    {
        var tempFile = Path.GetTempFileName();
        try
        {
            File.WriteAllText(tempFile, "test content");
            using var sha1 = SHA1.Create();
            using var stream = File.OpenRead(tempFile);
            string hash = BitConverter.ToString(sha1.ComputeHash(stream)).Replace("-", "").ToLowerInvariant();

            var checker = new FileChecker { Hash = hash };
            var result = checker.Check(tempFile);
            result.Should().BeNull();
        }
        finally
        {
            File.Delete(tempFile);
        }
    }

    [Fact]
    public void FileChecker_Check_JsonValidation_Works()
    {
        var tempFile = Path.GetTempFileName();
        try
        {
            File.WriteAllText(tempFile, "{ invalid json }");
            var checker = new FileChecker { IsJson = true };
            var result = checker.Check(tempFile);
            result.Should().NotBeNull();
            result.Should().Contain("JSON 格式无效");
        }
        finally
        {
            File.Delete(tempFile);
        }
    }

    [Fact]
    public void DownloadProgress_Record_WorksCorrectly()
    {
        var progress = new DownloadProgress(
            BytesReceived: 1024,
            TotalBytes: 2048,
            SpeedBytesPerSecond: 512,
            Elapsed: TimeSpan.FromSeconds(2),
            EstimatedRemaining: TimeSpan.FromSeconds(2));

        progress.BytesReceived.Should().Be(1024);
        progress.TotalBytes.Should().Be(2048);
        progress.SpeedBytesPerSecond.Should().Be(512);
    }

    [Fact]
    public void DownloadResult_Record_WorksCorrectly()
    {
        var result = new DownloadResult(
            Success: true,
            FilePath: "/tmp/file.jar",
            BytesDownloaded: 1024,
            Duration: TimeSpan.FromSeconds(1));

        result.Success.Should().BeTrue();
        result.FilePath.Should().Be("/tmp/file.jar");
        result.BytesDownloaded.Should().Be(1024);
    }
}