using System.Net.Http;
using System.Text.RegularExpressions;

namespace PCL.Server.Core.Download;

/// <summary>
/// 下载源信息
/// </summary>
public record DownloadSource(string Url, int Priority = 0, string? Name = null);

/// <summary>
/// 文件校验器
/// </summary>
public class FileChecker
{
    public long MinSize { get; set; } = 0;
    public long ActualSize { get; set; } = -1;
    public string? Hash { get; set; }
    public bool IsJson { get; set; } = false;

    /// <summary>
    /// 校验文件，返回错误信息；通过则返回 null
    /// </summary>
    public string? Check(string filePath)
    {
        if (!File.Exists(filePath))
            return "文件不存在";

        var info = new FileInfo(filePath);

        // 大小校验
        if (MinSize > 0 && info.Length < MinSize)
            return $"文件大小不足（需要至少 {MinSize} 字节，实际 {info.Length} 字节）";

        if (ActualSize > 0 && info.Length != ActualSize)
            return $"文件大小不匹配（期望 {ActualSize} 字节，实际 {info.Length} 字节）";

        // Hash 校验
        if (!string.IsNullOrEmpty(Hash))
        {
            string computedHash;
            using (var sha1 = System.Security.Cryptography.SHA1.Create())
            using (var stream = File.OpenRead(filePath))
            {
                computedHash = BitConverter.ToString(sha1.ComputeHash(stream)).Replace("-", "").ToLowerInvariant();
            }

            if (!computedHash.Equals(Hash, StringComparison.OrdinalIgnoreCase))
                return $"SHA1 校验失败（期望 {Hash}，实际 {computedHash}）";
        }

        // JSON 格式校验
        if (IsJson)
        {
            try
            {
                var text = File.ReadAllText(filePath);
                Newtonsoft.Json.Linq.JToken.Parse(text);
            }
            catch (Exception ex)
            {
                return $"JSON 格式无效: {ex.Message}";
            }
        }

        return null;
    }
}

/// <summary>
/// 网络文件下载信息
/// </summary>
public class NetFile
{
    public IList<DownloadSource> Sources { get; }
    public string LocalPath { get; set; }
    public string LocalName => Path.GetFileName(LocalPath);
    public FileChecker Check { get; }
    public string? Referer { get; set; }
    public Dictionary<string, string> Headers { get; } = new();
    public long? ContentLength { get; set; }

    public NetFile(string url, string localPath, FileChecker? check = null)
        : this(new[] { new DownloadSource(url) }, localPath, check)
    {
    }

    public NetFile(IEnumerable<string> urls, string localPath, FileChecker? check = null)
        : this(urls.Select(u => new DownloadSource(u)).ToList(), localPath, check)
    {
    }

    public NetFile(IList<DownloadSource> sources, string localPath, FileChecker? check = null)
    {
        Sources = sources ?? throw new ArgumentNullException(nameof(sources));
        if (!Sources.Any()) throw new ArgumentException("至少需要一个下载源", nameof(sources));
        LocalPath = localPath ?? throw new ArgumentNullException(nameof(localPath));
        Check = check ?? new FileChecker();
    }

    /// <summary>
    /// 获取按优先级排序的下载 URL 列表
    /// </summary>
    public IEnumerable<string> GetOrderedUrls()
    {
        return Sources.OrderBy(s => s.Priority).Select(s => s.Url);
    }

    /// <summary>
    /// 创建带镜像源的 NetFile
    /// </summary>
    public static NetFile WithMirrors(string primaryUrl, string mirrorUrl, string localPath, FileChecker? check = null)
    {
        return new NetFile(new[]
        {
            new DownloadSource(primaryUrl, 0, "Primary"),
            new DownloadSource(mirrorUrl, 1, "Mirror")
        }, localPath, check);
    }

    /// <summary>
    /// 从 PCL 风格的 URL 列表创建（自动替换 mojang -> bmclapi）
    /// </summary>
    public static NetFile FromPclSources(string primaryUrl, string localPath, FileChecker? check = null)
    {
        string mirrorUrl = primaryUrl
            .Replace("piston-meta.mojang.com", "bmclapi2.bangbang93.com")
            .Replace("piston-data.mojang.com", "bmclapi2.bangbang93.com")
            .Replace("launcher.mojang.com", "bmclapi2.bangbang93.com")
            .Replace("libraries.minecraft.net", "bmclapi2.bangbang93.com/maven")
            .Replace("files.minecraftforge.net", "bmclapi2.bangbang93.com/forge");

        return WithMirrors(primaryUrl, mirrorUrl, localPath, check);
    }
}

/// <summary>
/// 下载进度信息
/// </summary>
public record DownloadProgress(
    long BytesReceived,
    long TotalBytes,
    double SpeedBytesPerSecond,
    TimeSpan Elapsed,
    TimeSpan? EstimatedRemaining);

/// <summary>
/// 下载结果
/// </summary>
public record DownloadResult(
    bool Success,
    string FilePath,
    string? ErrorMessage = null,
    long BytesDownloaded = 0,
    TimeSpan Duration = default);