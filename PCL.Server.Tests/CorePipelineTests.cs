using System.Net;
using PCL.Server.Core.Download;
using PCL.Server.Core.Java;
using Xunit;

namespace PCL.Server.Tests;

public sealed class CorePipelineTests : IDisposable
{
    private readonly DirectoryInfo _dir = Directory.CreateTempSubdirectory();
    public void Dispose() => _dir.Delete(true);

    private sealed class Handler(Func<string, string> respond) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken ct)
        {
            ct.ThrowIfCancellationRequested();
            return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK)
            {
                Content = new StringContent(respond(request.RequestUri!.AbsolutePath))
            });
        }
    }

    [Theory]
    [InlineData(true)]
    [InlineData(false)]
    public async Task ComboChecksBeforeReplacingAndStopsOnFailure(bool validMirror)
    {
        var requests = new List<string>();
        using var http = new HttpClient(new Handler(path =>
        {
            requests.Add(path);
            return path == "/mirror" && validMirror ? "good" : "bad";
        }));
        var path = Path.Combine(_dir.FullName, "server.jar");
        await File.WriteAllTextAsync(path, "old");
        var file = NetFile.WithMirrors("https://example.org/source", "https://example.org/mirror", path,
            new FileChecker { ActualSize = 4 });
        var download = new LoaderDownload("download", [file], httpClient: http);
        bool ran = false;
        var next = new LoaderWorker("next", (_, _) => { ran = true; return Task.CompletedTask; });
        var combo = new LoaderCombo<object>("combo", [download, next]);
        combo.Start();
        await combo.WaitAsync().WaitAsync(TimeSpan.FromSeconds(5));
        Assert.Equal(new[] { "/source", "/mirror" }, requests);
        Assert.Equal(validMirror ? LoadState.Finished : LoadState.Failed, combo.State);
        Assert.Equal(validMirror, ran);
        Assert.Equal(validMirror ? "good" : "old", await File.ReadAllTextAsync(path));
        Assert.Empty(_dir.GetFiles("*.part"));
        if (validMirror) Assert.Equal(new DownloadSummary(1, 1, 0, 4), download.Output);
        else Assert.IsType<InvalidOperationException>(combo.Error);
    }

    [Fact]
    public async Task CancelWaitsForActiveChildAndSkipsRemainingTasks()
    {
        var started = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var child = new LoaderWorker("running", async (ct, _) =>
        {
            started.SetResult();
            await Task.Delay(Timeout.Infinite, ct);
        });
        var next = new LoaderWorker("next", (_, _) => Task.CompletedTask);
        var combo = new LoaderCombo<object>("combo", [child, next]);
        combo.Start();
        await started.Task.WaitAsync(TimeSpan.FromSeconds(5));
        combo.Cancel();
        await combo.WaitAsync().WaitAsync(TimeSpan.FromSeconds(5));
        Assert.Equal(LoadState.Canceled, child.State);
        Assert.Equal(LoadState.Canceled, combo.State);
        Assert.Equal(LoadState.Waiting, next.State);
    }

    [Fact]
    public async Task JavaDownloadFiltersIncompatibleRecommendationAndStartsLoader()
    {
        const string components = """
            {"legacy":[{"version":{"name":"8u202"},"manifest":{"url":"https://example.org/legacy"}}],
             "modern":[{"version":{"name":"21.0.1.1-1"},"manifest":{"url":"https://example.org/modern"}}]}
            """;
        var platforms = new[] { "linux", "linux-i386", "mac-os", "mac-os-arm64", "windows-x64", "windows-x86", "windows-arm64" };
        var index = "{" + string.Join(",", platforms.Select(p => $"\"{p}\":{components}")) + "}";
        using var http = new HttpClient(new Handler(path => path switch
        {
            "/modern" => """{"files":{"release":{"downloads":{"raw":{"url":"https://example.org/file","size":2}}}}}""",
            "/file" => "ok",
            _ when path.EndsWith("/all.json") => index,
            _ => throw new InvalidOperationException(path)
        }));
        var manager = new JavaManager(_dir.FullName, http);
        var result = await manager.DownloadJavaAsync(JavaVersionRange.AtLeast(new Version(21, 0)), "legacy");
        Assert.Null(result); // 测试清单只含 release 文件，不应将其识别为完整 Java。
        if (OperatingSystem.IsLinux() && System.Runtime.InteropServices.RuntimeInformation.OSArchitecture == System.Runtime.InteropServices.Architecture.Arm64)
            Assert.False(Directory.Exists(Path.Combine(_dir.FullName, "runtime")));
        else
            Assert.Equal("ok", await File.ReadAllTextAsync(Path.Combine(_dir.FullName, "runtime", "modern", "release")));
    }
}
