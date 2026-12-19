using System.Threading.Tasks;

namespace PCL.Server.Desktop.Services;

public interface IUpdateChecker
{
    Task<UpdateInfo?> CheckForUpdatesAsync(bool silent = false);
    event Action<UpdateInfo>? UpdateAvailable;
}

public class UpdateInfo
{
    public string Version { get; set; } = "";
    public string ReleaseNotes { get; set; } = "";
    public string DownloadUrl { get; set; } = "";
    public DateTime PublishedAt { get; set; }
    public bool IsPrerelease { get; set; }
}