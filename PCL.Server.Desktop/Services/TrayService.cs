using System;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading.Tasks;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Media;
using Avalonia.Media.Imaging;
using Avalonia.Platform;
using PCL.Server.Core.Instance;
using PCL.Server.Core.Launch;
using PCL.Server.Core.Java;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Desktop.Services;

public class TrayService : ITrayService
{
    private readonly IInstanceStore _store;
    private readonly IProcessManager _processes;
    private readonly IServerTypeResolverFactory _resolverFactory;
    private readonly JavaManager _javaManager;
    private readonly Func<Window> _windowFactory;
    private Window? _window;
    private NativeMenu? _trayMenu;
    private TrayIcon? _trayIcon;
    private bool _disposed;

    public event Action? ShowRequested;
    public event Action? ExitRequested;

    public TrayService(
        IInstanceStore store,
        IProcessManager processes,
        IServerTypeResolverFactory resolverFactory,
        JavaManager javaManager,
        Func<Window> windowFactory)
    {
        _store = store;
        _processes = processes;
        _resolverFactory = resolverFactory;
        _javaManager = javaManager;
        _windowFactory = windowFactory;
    }

    public void Initialize()
    {
        if (_trayIcon != null) return;

        _trayMenu = BuildMenu();
        _trayIcon = new TrayIcon
        {
            Icon = LoadIcon(),
            ToolTipText = "PCL Server",
            Menu = _trayMenu
        };

        _trayIcon.Clicked += (_, _) => ShowRequested?.Invoke();
    }

    private NativeMenu BuildMenu()
    {
        var menu = new NativeMenu();

        // Show/Hide item
        var showItem = new NativeMenuItem { Header = "显示面板" };
        showItem.Click += (_, _) => ShowRequested?.Invoke();
        menu.Items.Add(showItem);

        menu.Items.Add(new NativeMenuItemSeparator());

        // Server quick actions
        var serversMenu = new NativeMenu();
        var serversItem = new NativeMenuItem { Header = "服务器", Menu = serversMenu };
        menu.Items.Add(serversItem);

        // Refresh servers submenu
        _ = RefreshServersMenuAsync(serversMenu);

        menu.Items.Add(new NativeMenuItemSeparator());

        // Auto-start toggle
        var autoStartItem = new NativeMenuItem { Header = "开机自启", IsChecked = IsAutoStartEnabled() };
        autoStartItem.Click += (_, _) => ToggleAutoStart(autoStartItem);
        menu.Items.Add(autoStartItem);

        // Check for updates
        var updateItem = new NativeMenuItem { Header = "检查更新" };
        updateItem.Click += async (_, _) => await CheckForUpdatesAsync();
        menu.Items.Add(updateItem);

        menu.Items.Add(new NativeMenuItemSeparator());

        // Exit
        var exitItem = new NativeMenuItem { Header = "退出" };
        exitItem.Click += (_, _) => ExitRequested?.Invoke();
        menu.Items.Add(exitItem);

        return menu;
    }

    private bool IsAutoStartEnabled()
    {
        try
        {
            return File.Exists(GetStartupShortcutPath());
        }
        catch { return false; }
    }

    private async Task RefreshServersMenuAsync(NativeMenu serversMenu)
    {
        serversMenu.Items.Clear();

        try
        {
            var configs = await _store.ListAsync();
            if (configs.Count == 0)
            {
                var emptyItem = new NativeMenuItem { Header = "暂无服务器", IsEnabled = false };
                serversMenu.Items.Add(emptyItem);
                return;
            }

            foreach (var config in configs)
            {
                var running = _processes.IsRunning(config.Id);
                var serverItem = new NativeMenuItem { Header = $"{config.Name} ({config.McVersion}) {(running ? "●" : "○")}" };

                var serverMenu = new NativeMenu();
                serverItem.Menu = serverMenu;

                var startStopItem = new NativeMenuItem { Header = running ? "停止" : "启动" };
                startStopItem.Click += async (_, _) =>
                {
                    if (running)
                        await _processes.StopAsync(config.Id, TimeSpan.FromSeconds(30));
                    else
                    {
                        var launcher = new PCL.Server.Core.Launch.ServerLauncher(_resolverFactory, _javaManager, _processes);
                        await launcher.StartAsync(config);
                    }
                    _ = RefreshServersMenuAsync(serversMenu);
                };
                serverMenu.Items.Add(startStopItem);

                var openFolderItem = new NativeMenuItem { Header = "打开目录" };
                openFolderItem.Click += (_, _) =>
                {
                    if (Directory.Exists(config.Directory))
                    {
                        try { System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(config.Directory) { UseShellExecute = true })?.Dispose(); }
                        catch { }
                    }
                };
                serverMenu.Items.Add(openFolderItem);

                serverMenu.Items.Add(new NativeMenuItemSeparator());

                var showItem = new NativeMenuItem { Header = "显示面板" };
                showItem.Click += (_, _) => ShowRequested?.Invoke();
                serverMenu.Items.Add(showItem);

                serversMenu.Items.Add(serverItem);
            }
        }
        catch
        {
            var errorItem = new NativeMenuItem { Header = "加载失败", IsEnabled = false };
            serversMenu.Items.Add(errorItem);
        }
    }

    private void ToggleAutoStart(NativeMenuItem item)
    {
        var enabled = !item.IsChecked;
        item.IsChecked = enabled;
        try
        {
            var startupPath = GetStartupShortcutPath();
            if (enabled)
            {
                var exePath = Environment.ProcessPath;
                if (!string.IsNullOrEmpty(exePath))
                    CreateShortcut(startupPath, exePath, "--minimized");
            }
            else
            {
                if (File.Exists(startupPath))
                    File.Delete(startupPath);
            }
        }
        catch { }
    }

    private string GetStartupShortcutPath()
    {
        var startup = Environment.GetFolderPath(Environment.SpecialFolder.Startup);
        return Path.Combine(startup, "PCL Server.lnk");
    }

    private void CreateShortcut(string shortcutPath, string targetPath, string arguments)
    {
        // Use Windows Script Host COM to create shortcut (Windows only)
        if (!OperatingSystem.IsWindows()) return;

        try
        {
            var type = Type.GetTypeFromProgID("WScript.Shell");
            if (type == null) return;

            dynamic shell = Activator.CreateInstance(type)!;
            dynamic shortcut = shell.CreateShortcut(shortcutPath);
            shortcut.TargetPath = targetPath;
            shortcut.Arguments = arguments;
            shortcut.WorkingDirectory = Path.GetDirectoryName(targetPath);
            shortcut.Save();
        }
        catch { }
    }

    private async Task CheckForUpdatesAsync()
    {
        try
        {
            using var client = new System.Net.Http.HttpClient();
            client.DefaultRequestHeaders.UserAgent.ParseAdd("PCL.Server.Desktop");
            var response = await client.GetStringAsync("https://api.github.com/repos/xfcnl/PCL-Server/releases/latest");
            // Parse JSON for version - simplified
            ShowNotification("检查更新", "更新检查功能开发中...", NotificationType.Info);
        }
        catch
        {
            ShowNotification("检查更新", "无法连接到更新服务器", NotificationType.Error);
        }
    }

    private WindowIcon? LoadIcon()
    {
        try
        {
            // Try to load from assets first
            var assetUri = new Uri("avares://PCL.Server.Desktop/Assets/icon.ico");
            if (AssetLoader.Exists(assetUri))
            {
                using var stream = AssetLoader.Open(assetUri);
                return new WindowIcon(stream);
            }

            // Fallback: create a simple icon programmatically
            return CreateDefaultIcon();
        }
        catch
        {
            return CreateDefaultIcon();
        }
    }

    private WindowIcon? CreateDefaultIcon()
    {
        // Return null to use system default icon
        // A proper .ico file should be added to Assets/icon.ico
        return null;
    }

    public void SetToolTip(string text)
    {
        if (_trayIcon != null)
            _trayIcon.ToolTipText = text;
    }

    public void ShowNotification(string title, string message, NotificationType type = NotificationType.Info)
    {
        // Avalonia doesn't have native tray notifications, would need platform-specific implementation
        // For now, we'll just update the tooltip or log
        if (_trayIcon != null)
            _trayIcon.ToolTipText = $"{title}: {message}";
    }

    public void ShowWindow()
    {
        if (_window == null || !_window.IsVisible)
        {
            _window = _windowFactory();
            _window.Closing += (_, e) =>
            {
                if (!_disposed)
                {
                    e.Cancel = true;
                    _window!.Hide();
                }
            };
            _window.Show();
        }
        else
        {
            _window.Activate();
            _window.WindowState = WindowState.Normal;
        }
    }

    public void HideWindow()
    {
        _window?.Hide();
    }

    public void Dispose()
    {
        if (_disposed) return;
        _disposed = true;

        _trayIcon?.Dispose();
        _trayIcon = null;
        _trayMenu = null;
    }
}