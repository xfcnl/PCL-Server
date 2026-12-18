using System.Text.Json;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;

namespace PCL.Server.Desktop;

public sealed record PanelPreferences
{
    public string InstallDirectory { get; init; } = Path.Combine(Program.DataDirectory, "servers");
    public bool RememberServer { get; init; } = true;
    public int ConsoleFontSize { get; init; } = 13;
    public bool WrapLog { get; init; } = true;
}

public partial class MainViewModel
{
    private static string PreferencesPath => Path.Combine(Program.DataDirectory, "desktop-settings.json");
    public bool IsPanelSettings => ActivePage == DesktopPage.PanelSettings;
    [ObservableProperty] private PanelPreferences _panelSettings = new();
    [ObservableProperty] private string _installDirectory = "";
    [ObservableProperty] private bool _rememberServer;
    [ObservableProperty] private int _consoleFontSize;
    [ObservableProperty] private bool _wrapLog;
    [ObservableProperty] private string _preferencesNotice = "";

    private void LoadPanelSettings()
    {
        try
        {
            if (!File.Exists(PreferencesPath)) return;
            var settings = JsonSerializer.Deserialize<PanelPreferences>(File.ReadAllText(PreferencesPath));
            if (settings == null || string.IsNullOrWhiteSpace(settings.InstallDirectory) ||
                !Path.IsPathFullyQualified(settings.InstallDirectory) || settings.ConsoleFontSize is < 10 or > 24)
                throw new JsonException("设置值无效");
            PanelSettings = settings;
        }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException or JsonException)
        {
            PreferencesNotice = $"读取失败，已使用默认值。保存会覆盖原设置：{ex.Message}";
        }
    }

    private void OpenSettings()
    {
        if (IsPanelSettings) return;
        EditPreferences(PanelSettings);
        ActivePage = DesktopPage.PanelSettings;
    }

    private void EditPreferences(PanelPreferences settings)
    {
        InstallDirectory = settings.InstallDirectory;
        RememberServer = settings.RememberServer;
        ConsoleFontSize = settings.ConsoleFontSize;
        WrapLog = settings.WrapLog;
    }

    [RelayCommand]
    private async Task ChooseInstallDirectoryAsync()
    {
        var path = await _dialogService.ShowFolderPickerAsync("选择新服务器的默认安装目录");
        if (path != null) InstallDirectory = path;
    }

    [RelayCommand]
    private void ResetPreferences()
    {
        EditPreferences(new());
        PreferencesNotice = "已填入默认值，点击保存后生效。";
    }

    [RelayCommand]
    private async Task SavePreferencesAsync()
    {
        var settings = new PanelPreferences
        {
            InstallDirectory = InstallDirectory, RememberServer = RememberServer,
            ConsoleFontSize = ConsoleFontSize, WrapLog = WrapLog
        };
        var temp = PreferencesPath + $".{Guid.NewGuid():N}.tmp";
        try
        {
            Directory.CreateDirectory(Program.DataDirectory);
            await File.WriteAllTextAsync(temp, JsonSerializer.Serialize(settings));
            File.Move(temp, PreferencesPath, true);
            PanelSettings = settings;
            PreferencesNotice = "面板设置已保存。";
        }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException)
        {
            PreferencesNotice = $"保存失败：{ex.Message}";
        }
        finally
        {
            try { File.Delete(temp); }
            catch (Exception ex) when (ex is IOException or UnauthorizedAccessException) { System.Diagnostics.Debug.WriteLine(ex); }
        }
    }
}
