using System;
using System.Net.Http;
using System.Text.Json;
using System.Threading.Tasks;
using Microsoft.Extensions.Logging;

namespace PCL.Server.Desktop.Services;

public class UpdateChecker : IUpdateChecker
{
    private readonly HttpClient _httpClient;
    private readonly ILogger<UpdateChecker> _logger;
    private readonly string _currentVersion;
    private const string RepoOwner = "xfcnl";
    private const string RepoName = "PCL-Server";
    private const string ApiUrl = "https://api.github.com/repos/" + RepoOwner + "/" + RepoName + "/releases/latest";

    public event Action<UpdateInfo>? UpdateAvailable;

    public UpdateChecker(ILogger<UpdateChecker> logger, string currentVersion = "1.0.0")
    {
        _logger = logger;
        _currentVersion = currentVersion;
        _httpClient = new HttpClient();
        _httpClient.DefaultRequestHeaders.UserAgent.ParseAdd("PCL.Server.Desktop/" + currentVersion);
    }

    public async Task<UpdateInfo?> CheckForUpdatesAsync(bool silent = false)
    {
        try
        {
            var response = await _httpClient.GetStringAsync(ApiUrl);
            using var doc = JsonDocument.Parse(response);

            var root = doc.RootElement;
            var tagName = root.GetProperty("tag_name").GetString() ?? "";
            var version = tagName.TrimStart('v', 'V');
            var releaseNotes = root.GetProperty("body").GetString() ?? "";
            var publishedAt = root.GetProperty("published_at").GetDateTime();
            var isPrerelease = root.GetProperty("prerelease").GetBoolean();

            // Find the download URL for the current platform
            string downloadUrl = "";
            if (root.TryGetProperty("assets", out var assets))
            {
                foreach (var asset in assets.EnumerateArray())
                {
                    var name = asset.GetProperty("name").GetString() ?? "";
                    if (IsPlatformAsset(name))
                    {
                        downloadUrl = asset.GetProperty("browser_download_url").GetString() ?? "";
                        break;
                    }
                }
            }

            var updateInfo = new UpdateInfo
            {
                Version = version,
                ReleaseNotes = releaseNotes,
                DownloadUrl = downloadUrl,
                PublishedAt = publishedAt,
                IsPrerelease = isPrerelease
            };

            if (IsNewerVersion(version, _currentVersion))
            {
                _logger.LogInformation("Update available: {Version}", version);
                UpdateAvailable?.Invoke(updateInfo);
                return updateInfo;
            }
            else
            {
                if (!silent)
                    _logger.LogInformation("No updates available. Current: {Current}, Latest: {Latest}", _currentVersion, version);
                return null;
            }
        }
        catch (Exception ex)
        {
            _logger.LogError(ex, "Failed to check for updates");
            if (!silent)
            {
                // Return error info
                return new UpdateInfo
                {
                    Version = "error",
                    ReleaseNotes = ex.Message,
                    PublishedAt = DateTime.UtcNow
                };
            }
            return null;
        }
    }

    private bool IsPlatformAsset(string name)
    {
        var rid = GetCurrentRid();
        return name.Contains(rid, StringComparison.OrdinalIgnoreCase) ||
               (OperatingSystem.IsWindows() && name.EndsWith(".exe", StringComparison.OrdinalIgnoreCase)) ||
               (OperatingSystem.IsLinux() && (name.EndsWith(".AppImage", StringComparison.OrdinalIgnoreCase) || name.EndsWith(".tar.gz", StringComparison.OrdinalIgnoreCase))) ||
               (OperatingSystem.IsMacOS() && (name.EndsWith(".dmg", StringComparison.OrdinalIgnoreCase) || name.EndsWith(".tar.gz", StringComparison.OrdinalIgnoreCase)));
    }

    private string GetCurrentRid()
    {
        if (OperatingSystem.IsWindows()) return "win-x64";
        if (OperatingSystem.IsLinux()) return "linux-x64";
        if (OperatingSystem.IsMacOS()) return "osx-x64";
        return "unknown";
    }

    private bool IsNewerVersion(string latest, string current)
    {
        try
        {
            var latestVer = Version.Parse(latest);
            var currentVer = Version.Parse(current);
            return latestVer > currentVer;
        }
        catch
        {
            // Fallback to string comparison for non-standard versions
            return string.Compare(latest, current, StringComparison.Ordinal) > 0;
        }
    }
}