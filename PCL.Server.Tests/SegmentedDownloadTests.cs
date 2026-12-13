using System.Net;
using System.Net.Http.Headers;
using System.Security.Cryptography;
using PCL.Server.Core.Download;
using Xunit;

namespace PCL.Server.Tests;

public sealed class SegmentedDownloadTests : IDisposable
{
    private readonly DirectoryInfo _dir = Directory.CreateTempSubdirectory();
    public void Dispose() => _dir.Delete(true);

    private sealed class Source(byte[] bytes, string mode) : HttpMessageHandler
    {
        public int Ranges, Whole;
        public readonly TaskCompletionSource Overlap = new(TaskCreationOptions.RunContinuationsAsynchronously);

        protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken token)
        {
            Assert.Equal("test", request.Headers.GetValues("X-Download").Single());
            var range = request.Headers.Range?.Ranges.Single();
            if (range == null || mode == "ignore")
            {
                Interlocked.Increment(ref Whole);
                return new(HttpStatusCode.OK) { Content = new ByteArrayContent(bytes) };
            }
            Interlocked.Increment(ref Ranges);
            int from = (int)range.From!.Value;
            int to = Math.Min(bytes.Length - 1, (int)range.To!.Value);
            if (from != 0)
            {
                Assert.Equal("\"v1\"", request.Headers.IfRange?.EntityTag?.Tag);
                if (mode is "parallel" or "cancel")
                {
                    if (from > 2 * 1024 * 1024) Overlap.TrySetResult();
                    await Overlap.Task.WaitAsync(TimeSpan.FromSeconds(5), token);
                    if (mode == "cancel") await Task.Delay(Timeout.Infinite, token);
                }
            }
            var content = new ByteArrayContent(bytes, from, to - from + 1);
            content.Headers.ContentRange = new ContentRangeHeaderValue(mode == "wrong" ? 0 : from, to, bytes.Length);
            var result = new HttpResponseMessage(HttpStatusCode.PartialContent) { Content = content };
            if (mode != "unverified") result.Headers.ETag = new EntityTagHeaderValue("\"v1\"");
            return result;
        }
    }

    [Theory]
    [InlineData("parallel")]
    [InlineData("ignore")]
    [InlineData("wrong")]
    [InlineData("unverified")]
    [InlineData("cancel")]
    public async Task HandlesRangesAndPreservesDestinationOnCancel(string mode)
    {
        byte[] bytes = new byte[5 * 1024 * 1024 + 7];
        new Random(42).NextBytes(bytes);
        var source = new Source(bytes, mode);
        using var http = new HttpClient(source);
        var path = Path.Combine(_dir.FullName, "server.jar");
        await File.WriteAllTextAsync(path, "old");
        var file = new NetFile("https://example.org/server.jar", path, new FileChecker
        {
            ActualSize = bytes.Length,
            Hash = mode == "unverified" ? null : Convert.ToHexString(SHA1.HashData(bytes))
        });
        file.Headers.Add("X-Download", "test");
        var loader = new LoaderDownload("range", [file], httpClient: http);
        loader.Start([file]);
        if (mode == "cancel")
        {
            await source.Overlap.Task.WaitAsync(TimeSpan.FromSeconds(5));
            loader.Cancel();
        }
        await loader.WaitAsync().WaitAsync(TimeSpan.FromSeconds(12));
        Assert.Empty(_dir.GetFiles("*.part"));
        if (mode == "cancel")
        {
            Assert.Equal(LoadState.Canceled, loader.State);
            Assert.Equal("old", await File.ReadAllTextAsync(path));
            Assert.Equal(0, source.Whole);
            return;
        }
        Assert.Equal(LoadState.Finished, loader.State);
        Assert.Equal(mode == "parallel" ? 0 : 1, source.Whole);
        if (mode == "parallel") Assert.Equal(3, source.Ranges);
        Assert.True(bytes.AsSpan().SequenceEqual(File.ReadAllBytes(path)));
    }
}
