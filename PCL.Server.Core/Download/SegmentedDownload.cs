using System.Net;
using System.Net.Http.Headers;

namespace PCL.Server.Core.Download;

internal static class SegmentedDownload
{
    private const int Chunk = 2 * 1024 * 1024;
    private const int Connections = 4;

    // 首段同时探测 Range；忽略 Range 的源直接复用 200 响应，不重复下载。
    public static async Task<long> SaveAsync(HttpClient client, Func<HttpRequestMessage> createRequest,
        string temp, long? size, bool hasHash, Action<double>? report, CancellationToken ct)
    {
        double highest = 0;
        var gate = new object();
        void Progress(long bytes, long total)
        {
            if (report == null || total <= 0) return;
            lock (gate)
            {
                double fraction = (double)bytes / total;
                if (fraction <= highest) return;
                highest = fraction;
                report(fraction);
            }
        }

        bool probe = size is null or <= 0 or > Chunk;
        using (var request = createRequest())
        {
            if (probe) request.Headers.Range = new RangeHeaderValue(0, Chunk - 1);
            using var response = await client.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, ct);
            if (!probe || response.StatusCode == HttpStatusCode.OK)
                return await SaveWholeAsync(response);

            if (response.StatusCode == HttpStatusCode.PartialContent &&
                response.Content.Headers.ContentRange?.Length is long total && total > 0 &&
                (size is null or <= 0 || total == size) && Valid(response, 0, Math.Min(total, Chunk), total))
            {
                if (total <= Chunk) return await SaveWholeAsync(response, total);
                var tag = response.Headers.ETag is { IsWeak: false } strong ? strong : null;
                // 无校验值也无强 ETag 时，不能保证不同请求拿到的是同一版文件。
                if (tag != null || hasHash)
                {
                    try
                    {
                        await SavePartsAsync(response, total, tag);
                        return total;
                    }
                    catch (Exception ex) when (!ct.IsCancellationRequested && ex is HttpRequestException or InvalidDataException or EndOfStreamException)
                    {
                        // 等所有分段停止并关闭句柄后，再以普通 GET 覆盖临时文件。
                    }
                }
            }
            else if (response.StatusCode is not (HttpStatusCode.RequestedRangeNotSatisfiable or HttpStatusCode.BadRequest))
                response.EnsureSuccessStatusCode();
        }
        ct.ThrowIfCancellationRequested();
        using var ordinary = createRequest();
        using var full = await client.SendAsync(ordinary, HttpCompletionOption.ResponseHeadersRead, ct);
        return await SaveWholeAsync(full);

        async Task<long> SaveWholeAsync(HttpResponseMessage message, long? completeRange = null)
        {
            message.EnsureSuccessStatusCode();
            if (completeRange == null && message.StatusCode != HttpStatusCode.OK)
                throw new InvalidDataException("未收到完整文件响应");
            long length = completeRange ?? message.Content.Headers.ContentLength ?? -1;
            await using var source = await message.Content.ReadAsStreamAsync(ct);
            await using var output = File.Create(temp);
            var buffer = new byte[81920];
            long written = 0;
            int n;
            while ((n = await source.ReadAsync(buffer, ct)) > 0)
            {
                await output.WriteAsync(buffer.AsMemory(0, n), ct);
                written += n;
                Progress(written, length > 0 ? length : size ?? -1);
            }
            if (length >= 0 && written != length) throw new InvalidDataException("文件长度与响应不符");
            return written;
        }

        async Task SavePartsAsync(HttpResponseMessage first, long total, EntityTagHeaderValue? tag)
        {
            using var handle = File.OpenHandle(temp, FileMode.Create, FileAccess.Write, FileShare.None, FileOptions.Asynchronous);
            long written = 0;
            var options = new ParallelOptions { MaxDegreeOfParallelism = Connections, CancellationToken = ct };
            await Parallel.ForEachAsync(Enumerable.Range(0, checked((int)((total - 1) / Chunk + 1))), options, async (index, token) =>
            {
                long offset = (long)index * Chunk;
                long end = Math.Min(total, offset + Chunk);
                if (index == 0)
                {
                    await CopyAsync(first, offset, end, token);
                    return;
                }
                using var part = createRequest();
                part.Headers.Range = new RangeHeaderValue(offset, end - 1);
                if (tag != null) part.Headers.IfRange = new RangeConditionHeaderValue(tag);
                using var reply = await client.SendAsync(part, HttpCompletionOption.ResponseHeadersRead, token);
                if (!Valid(reply, offset, end, total) || (tag != null && reply.Headers.ETag is {} other && !tag.Equals(other)))
                    throw new InvalidDataException("分段范围或资源版本不符");
                await CopyAsync(reply, offset, end, token);
            });

            async Task CopyAsync(HttpResponseMessage message, long offset, long end, CancellationToken token)
            {
                await using var input = await message.Content.ReadAsStreamAsync(token);
                var buffer = new byte[81920];
                int n;
                while ((n = await input.ReadAsync(buffer, token)) > 0)
                {
                    if (n > end - offset) throw new InvalidDataException("分段超长");
                    await RandomAccess.WriteAsync(handle, buffer.AsMemory(0, n), offset, token);
                    offset += n;
                    Progress(Interlocked.Add(ref written, n), total);
                }
                if (offset != end) throw new EndOfStreamException("分段不完整");
            }
        }
    }

    private static bool Valid(HttpResponseMessage response, long start, long end, long total) =>
        response.StatusCode == HttpStatusCode.PartialContent && response.Content.Headers.ContentEncoding.Count == 0 &&
        response.Content.Headers.ContentRange is { Unit: "bytes" } range && range.From == start &&
        range.To == end - 1 && range.Length == total &&
        (response.Content.Headers.ContentLength is not long length || length == end - start);
}
