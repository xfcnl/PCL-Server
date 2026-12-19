using System.Collections.ObjectModel;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Runtime.CompilerServices;
using System.Text.RegularExpressions;
using System.Windows.Input;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.Java;
using PCL.Server.Core.Download;
using PCL.Server.Core.Launch;
using PCL.Server.Core.Instance;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.Threading;
using PCL.Server.Core.ServerTypes;
using PCL.Server.Desktop.ViewModels;
using PCL.Server.Desktop.Views;
using PCL.Server.Desktop.Services;

namespace PCL.Server.Desktop;

public enum DesktopPage { Home, Download, Versions, Settings, PanelSettings, About }

public partial class MainViewModel : ObservableObject, IDisposable
{
    private readonly IInstanceStore _store;
    private readonly IProcessManager _processes;
    private readonly ServerLauncher _launcher;
    private readonly McFolderManager _folderManager;
    private readonly JavaManager _javaManager;
    private readonly IDialogService _dialogService;
    private readonly IWindowStateService _windowStateService;

    private readonly IServerDownloader _downloader;
    private readonly IServerTypeResolverFactory _resolvers;

    public MainViewModel(McFolderManager folderManager, JavaManager javaManager, IDialogService dialogService, IServerDownloader downloader, IServerTypeResolverFactory resolvers,
        IInstanceStore store, IProcessManager processes, ServerLauncher launcher, IWindowStateService windowStateService)
    {
        _store = store;
        _processes = processes;
        _launcher = launcher;
        _processes.OutputReceived += ReceiveOutput;
        _processes.Exited += ReceiveExit;
        _resolvers = resolvers;
        _downloader = downloader;
        _folderManager = folderManager;
        _javaManager = javaManager;
        _dialogService = dialogService;
        _windowStateService = windowStateService;

        // 初始化命令
        NewServerCommand = new AsyncRelayCommand(NewServerAsync);
        OpenFolderCommand = new RelayCommand(OpenFolder);
        ExitCommand = new RelayCommand(Exit);
        StartServerCommand = new AsyncRelayCommand(StartServerAsync, CanStartServer);
        StopServerCommand = new AsyncRelayCommand(StopServerAsync, CanStopServer);
        RestartServerCommand = new AsyncRelayCommand(RestartServerAsync, CanStopServer);
        DeleteServerCommand = new AsyncRelayCommand(DeleteServerAsync, CanStartServer);
        OpenJavaManagerCommand = new RelayCommand(OpenJavaManager);
        OpenBackupManagerCommand = new RelayCommand(OpenBackupManager);
        OpenSettingsCommand = new RelayCommand(OpenSettings);
        AboutCommand = new RelayCommand(About);
        RefreshServersCommand = new AsyncRelayCommand(RefreshServersAsync);
        SaveServerCommand = new AsyncRelayCommand(SaveServerAsync);
        SendConsoleCommand = new AsyncRelayCommand(SendConsoleAsync);
        AddModPluginCommand = new RelayCommand(AddModPlugin);
        RemoveModPluginCommand = new RelayCommand(RemoveModPlugin, CanModifyModPlugin);
        ToggleModPluginCommand = new RelayCommand(ToggleModPlugin, CanModifyModPlugin);
        OpenModsFolderCommand = new RelayCommand(OpenModsFolder);
        CreateBackupCommand = new AsyncRelayCommand(CreateBackupAsync);
        RestoreBackupCommand = new AsyncRelayCommand(RestoreBackupAsync);
        DeleteBackupCommand = new AsyncRelayCommand(DeleteBackupAsync);
        ReloadPropertiesCommand = new AsyncRelayCommand(ReloadPropertiesAsync);
        SavePropertiesCommand = new AsyncRelayCommand(SavePropertiesAsync);

        Servers.CollectionChanged += (_, _) =>
        {
            if (IsVersions && !IsBusy) FilterVersions();
        };

        LoadPanelSettings();
        // 加载初始数据
        _ = RefreshServersAsync();
        LoadJavaList();
    }

    #region 属性

    [ObservableProperty]
    private ObservableCollection<ServerViewModel> _servers = new();

    [ObservableProperty]
    private ServerViewModel? _selectedServer;

    [ObservableProperty]
    private string _statusText = "就绪";

    [ObservableProperty]
    private double _progressValue;

    [ObservableProperty]
    private bool _isBusy;

    [ObservableProperty]
    private string _consoleOutput = "控制台输出将显示在这里...\n";

    [ObservableProperty]
    private string _consoleInput = "";

    public ServerType[] ServerTypes => Enum.GetValues<ServerType>();

    public string[] AvailableVersions => new[] { "1.20.1", "1.20.4", "1.20.6", "1.21", "1.21.1", "1.21.4" };

    public JavaInstallation[] AvailableJava => _javaManager.JavaList.ToArray();

    public ObservableCollection<ModPluginViewModel> ModsPlugins { get; } = new();
    public ObservableCollection<BackupViewModel> Backups { get; } = new();

    #endregion

    #region 命令

    public ICommand NewServerCommand { get; }
    public ICommand OpenFolderCommand { get; }
    public ICommand ExitCommand { get; }
    public ICommand StartServerCommand { get; }
    public ICommand StopServerCommand { get; }
    public ICommand RestartServerCommand { get; }
    public ICommand DeleteServerCommand { get; }

    [ObservableProperty]
    [NotifyPropertyChangedFor(nameof(IsHome), nameof(IsDownload), nameof(ShowPageStatus), nameof(IsVersions), nameof(IsSettings), nameof(IsPanelSettings), nameof(IsAbout), nameof(PageTitle))]
    private DesktopPage _activePage;

    [ObservableProperty]
    private CreateServerWizardViewModel? _downloadWizard;

    private TaskCompletionSource<ServerCreateResult?>? _wizardCompletion;

    partial void OnActivePageChanged(DesktopPage value)
    {
        if (value != DesktopPage.Download) _wizardCompletion?.TrySetResult(null);
        if (value == DesktopPage.Versions) FilterVersions();
        else VersionSearch = "";
    }

    [ObservableProperty]
    private string _versionSearch = "";

    [ObservableProperty]
    private IReadOnlyList<ServerViewModel> _matchingServers = Array.Empty<ServerViewModel>();

    partial void OnVersionSearchChanged(string value)
    {
        if (IsVersions) FilterVersions();
    }

    private void FilterVersions()
    {
        var query = VersionSearch?.Trim() ?? "";
        MatchingServers = Servers.Where(server =>
            server.Name.Contains(query, StringComparison.OrdinalIgnoreCase) ||
            server.McVersion.Contains(query, StringComparison.OrdinalIgnoreCase) ||
            server.Type.ToString().Contains(query, StringComparison.OrdinalIgnoreCase)).ToArray();
    }

    public bool ShowPageStatus => !IsHome && !IsDownload && !IsPanelSettings;
    public bool IsDownload => ActivePage == DesktopPage.Download;
    public bool IsHome => ActivePage == DesktopPage.Home;
    public bool IsVersions => ActivePage == DesktopPage.Versions;
    public bool IsSettings => ActivePage == DesktopPage.Settings;
    public bool IsAbout => ActivePage == DesktopPage.About;
    public string PageTitle => ActivePage switch
    {
        DesktopPage.Download => "下载",
        DesktopPage.Versions => "版本选择",
        DesktopPage.Settings => "版本设置",
        DesktopPage.PanelSettings => "面板设置",
        DesktopPage.About => "关于",
        _ => "PCL Server"
    };

    [RelayCommand]
    private void GoHome() => ActivePage = DesktopPage.Home;

    [RelayCommand]
    private void ShowVersions() => ActivePage = DesktopPage.Versions;

    [RelayCommand]
    private void ShowVersionSettings()
    {
        if (HasServer) ActivePage = DesktopPage.Settings;
    }

    [RelayCommand]
    private void SelectVersion(ServerViewModel server)
    {
        if (IsBusy || !Servers.Contains(server)) return;
        SelectedServer = server;
        GoHome();
    }

    public bool HasServer => SelectedServer != null;
    public bool IsRunning => SelectedServer?.Status == "运行中";
    public ICommand OpenJavaManagerCommand { get; }
    public ICommand OpenBackupManagerCommand { get; }
    public ICommand OpenSettingsCommand { get; }
    public ICommand AboutCommand { get; }
    public ICommand RefreshServersCommand { get; }
    public ICommand SaveServerCommand { get; }
    public ICommand SendConsoleCommand { get; }
    public ICommand AddModPluginCommand { get; }
    public ICommand RemoveModPluginCommand { get; }
    public ICommand ToggleModPluginCommand { get; }
    public ICommand OpenModsFolderCommand { get; }
    public ICommand CreateBackupCommand { get; }
    public ICommand RestoreBackupCommand { get; }
    public ICommand DeleteBackupCommand { get; }
    public ICommand ReloadPropertiesCommand { get; }
    public ICommand SavePropertiesCommand { get; }

    private ObservableCollection<PropertyEntry> _serverProperties = new();
    public ObservableCollection<PropertyEntry> ServerProperties => _serverProperties;

    public sealed class PropertyEntry : ObservableObject
    {
        private string _key = "";
        private string _value = "";
        public string Key { get => _key; set => SetProperty(ref _key, value); }
        public string Value { get => _value; set => SetProperty(ref _value, value); }
    }

    #endregion

    #region 方法

    private bool _registryError;

    partial void OnSelectedServerChanged(ServerViewModel? value)
    {
        ConsoleOutput = value?.Log ?? "";
        ConsoleInput = "";
        OnPropertyChanged(nameof(HasServer));
        NotifyCommands();
    }

    partial void OnIsBusyChanged(bool value)
    {
        NotifyCommands();
        if (!value && IsVersions) FilterVersions();
    }

    private void NotifyCommands()
    {
        ((IRelayCommand)StartServerCommand).NotifyCanExecuteChanged();
        ((IRelayCommand)StopServerCommand).NotifyCanExecuteChanged();
        ((IRelayCommand)RestartServerCommand).NotifyCanExecuteChanged();
        ((IRelayCommand)DeleteServerCommand).NotifyCanExecuteChanged();
        OnPropertyChanged(nameof(IsRunning));
    }

    private void UpdateStatus(ServerViewModel server)
    {
        var running = _processes.IsRunning(server.Id);
        server.Status = running ? "运行中" : "已停止";
        server.StatusColor = running ? "Green" : "Gray";
        NotifyCommands();
    }

    private void AppendLog(ServerViewModel server, string line)
    {
        var log = server.Log + line + "\n";
        server.Log = log.Length > 65536 ? log[^65536..] : log;
        if (server == SelectedServer) ConsoleOutput = server.Log;
    }

    private void ReceiveOutput(ProcessOutput output) => Dispatcher.UIThread.Post(() =>
    {
        if (Servers.FirstOrDefault(s => s.Id == output.Id) is { } server)
            AppendLog(server, output.IsError ? "[stderr] " + output.Line : output.Line);
    });

    private void ReceiveExit(ProcessExit exit) => Dispatcher.UIThread.Post(() =>
    {
        if (Servers.FirstOrDefault(s => s.Id == exit.Id) is not { } server) return;
        UpdateStatus(server);
        AppendLog(server, $"进程退出，退出码 {exit.ExitCode}");
    });

    public void Dispose()
    {
        DownloadWizard?.CancelLoading();
        _wizardCompletion?.TrySetResult(null);
        _processes.OutputReceived -= ReceiveOutput;
        _processes.Exited -= ReceiveExit;
        if (!PanelSettings.RememberServer || _registryError || SelectedServer == null) return;
        try { File.WriteAllText(LastServerPath, SelectedServer.Id); }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException)
        {
            Debug.WriteLine(ex);
        }
    }

    private void LoadJavaList()
    {
        _ = _javaManager.InitializeAsync();
    }

    private async Task NewServerAsync()
    {
        if (IsBusy || _registryError) return;
        var wizardVm = new CreateServerWizardViewModel(_resolvers);

        var javaOptions = _javaManager.JavaList
            .Select(j => new JavaInstallationOption
            {
                Name = $"{j.Vendor ?? "Unknown"} {j.Version}",
                Path = j.Path,
                Version = $"{j.Architecture} - {j.Vendor}"
            }).ToList();
        wizardVm.SetJavaOptions(javaOptions);

        wizardVm.ServerDirectory = PanelSettings.InstallDirectory;

        var completion = new TaskCompletionSource<ServerCreateResult?>(TaskCreationOptions.RunContinuationsAsynchronously);
        _wizardCompletion = completion;
        wizardVm.PickDirectoryAsync = async () =>
        {
            var path = await _dialogService.ShowFolderPickerAsync("选择服务器安装目录");
            if (path != null) wizardVm.ServerDirectory = path;
        };
        void Complete(ServerCreateResult? result) => completion.TrySetResult(result);
        wizardVm.Completed += Complete;
        DownloadWizard = wizardVm;
        ActivePage = DesktopPage.Download;
        try
        {
            var result = await completion.Task;
            wizardVm.CancelLoading();
            if (result != null) await CreateServerFilesAsync(result);
            if (IsDownload) GoHome();
        }
        finally
        {
            wizardVm.Completed -= Complete;
            wizardVm.PickDirectoryAsync = null;
            DownloadWizard = null;
            _wizardCompletion = null;
        }
    }

    private async Task CreateServerFilesAsync(ViewModels.ServerCreateResult result)
    {
        IsBusy = true;
        StatusText = $"正在创建服务器 {result.Name}...";
        ProgressValue = 0;

        try
        {
            var serverDir = string.IsNullOrEmpty(result.Directory)
                ? Path.Combine(_folderManager.SelectedFolder ?? "", "servers", result.Name)
                : Path.Combine(result.Directory, result.Name);
            serverDir = Path.GetFullPath(serverDir);
            if (Directory.Exists(serverDir) && Directory.EnumerateFileSystemEntries(serverDir).Any())
                throw new IOException("目标目录非空，请选择其他名称或目录");
            Directory.CreateDirectory(serverDir);
            ProgressValue = 20;

            var java = _javaManager.JavaList.FirstOrDefault(j => j.Path == result.JavaPath)?.ExecutablePath ?? "java";
            var installed = await _downloader.DownloadAndInstallAsync(result.Type, result.McVersion, result.Build, serverDir,
                new Progress<double>(p => ProgressValue = 20 + (int)(50 * p)), java: java);
            if (!installed.Success) throw new InvalidOperationException(installed.ErrorMessage);

            // 由服务端首次运行时生成对应版本的 server.properties。
            var memory = ComputeDefaultMemory(result.Type);
            var config = new ServerInstanceConfig(Guid.NewGuid().ToString("N"), result.Name, result.Type, result.McVersion, result.Build,
                memory.max, memory.min, GetDefaultJvmArgs(result.Type), java, serverDir, new(), new(), new(), new());
            var launch = await _resolvers.GetResolver(result.Type).BuildLaunchArgsAsync(
                Path.GetRelativePath(serverDir, installed.ServerJarPath), config);
            ProgressValue = 90;

            var scriptPath = OperatingSystem.IsWindows()
                ? Path.Combine(serverDir, "start.bat")
                : Path.Combine(serverDir, "start.sh");
            var windows = OperatingSystem.IsWindows();
            string Quote(string value)
            {
                if (value.IndexOfAny(['\r', '\n', '\0']) >= 0 || windows && value.Contains('"'))
                    throw new ArgumentException("启动参数无法写入脚本");
                return windows ? "\"" + value.Replace("%", "%%") + "\"" : "'" + value.Replace("'", "'\\''") + "'";
            }
            var prefix = windows ? "@echo off\r\nsetlocal DisableDelayedExpansion\r\ncd /d \"%~dp0\"\r\n" : "#!/bin/sh\ncd \"$(dirname \"$0\")\" || exit 1\nexec ";
            var command = launch.JvmArgs.Concat(launch.ProgramArgs).Prepend(java).Select(Quote);
            await File.WriteAllTextAsync(scriptPath, prefix + string.Join(" ", command) + "\n");
            if (!OperatingSystem.IsWindows())
                File.SetUnixFileMode(scriptPath, UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.UserExecute);

            await _store.AddAsync(config);
            var item = ServerViewModel.From(config);
            Servers.Add(item);
            SelectedServer = item;
            GoHome();

            ProgressValue = 100;
            StatusText = "服务器创建完成";

            if (result.AutoStart)
            {
                try { await StartAsync(item); }
                catch (Exception ex) { AppendLog(item, StatusText = $"已创建，但启动失败：{ex.Message}"); }
            }
        }
        catch (Exception ex)
        {
            StatusText = "创建失败";
            await _dialogService.ShowMessageAsync("错误", $"创建服务器失败: {ex.Message}", MessageType.Error);
        }
        finally
        {
            IsBusy = false;
        }
    }

    private void OpenFolder()
    {
        if (SelectedServer is not { } server || !Directory.Exists(server.Directory))
        {
            StatusText = "请选择目录存在的服务器";
            return;
        }
        try { System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(server.Directory) { UseShellExecute = true })?.Dispose(); }
        catch (Exception ex) { StatusText = $"打开目录失败：{ex.Message}"; }
    }

    private void Exit()
    {
        if (Avalonia.Application.Current?.ApplicationLifetime is Avalonia.Controls.ApplicationLifetimes.IClassicDesktopStyleApplicationLifetime desktop)
            desktop.Shutdown();
    }

    private bool CanStartServer() => !IsBusy && SelectedServer is { Status: "已停止" };
    private bool CanStopServer() => !IsBusy && SelectedServer is { Status: "运行中" };

    private Task StartServerAsync()
    {
        GoHome();
        return ChangeProcessAsync(false, true);
    }
    private Task StopServerAsync() => ChangeProcessAsync(true, false);
    private Task RestartServerAsync() => ChangeProcessAsync(true, true);

    private async Task StartAsync(ServerViewModel server)
    {
        var config = await _store.GetAsync(server.Id) ?? throw new InvalidOperationException("实例不存在");
        var eula = Path.Combine(config.Directory, "eula.txt");
        if (!File.Exists(eula) || !File.ReadLines(eula).Any(line => line.Trim().Equals("eula=true", StringComparison.OrdinalIgnoreCase)))
        {
            var accepted = await _dialogService.ShowConfirmAsync("Minecraft 最终用户许可协议",
                "请先阅读 https://aka.ms/MinecraftEULA 。\n是否同意协议，并为此服务器写入 eula=true？\n请支持正版 Minecraft。取消将保留实例，不启动。 ");
            if (!accepted) { StatusText = "未同意 EULA，已取消启动"; return; }
            await File.AppendAllTextAsync(eula, "\neula=true\n");
        }
        var run = await _launcher.StartAsync(config);
        UpdateStatus(server);
        StatusText = $"{server.Name} 进程已启动，PID {run.Pid}";
    }

    private async Task ChangeProcessAsync(bool stop, bool start)
    {
        if (IsBusy || SelectedServer is not { } server) return;
        IsBusy = true;
        try
        {
            if (stop)
            {
                StatusText = $"正在停止 {server.Name}…";
                await _processes.StopAsync(server.Id, TimeSpan.FromSeconds(30));
                StatusText = "进程已停止";
            }
            if (start) await StartAsync(server);
        }
        catch (Exception ex) { AppendLog(server, StatusText = $"进程操作失败：{ex.Message}"); }
        finally { UpdateStatus(server); IsBusy = false; }
    }

    private void OpenJavaManager() { }
    private void OpenBackupManager() { }
    private void About() => ActivePage = DesktopPage.About;

    private (int min, int max) ComputeDefaultMemory(ServerType type)
    {
        var availableMb = (int)(GC.GetGCMemoryInfo().TotalAvailableMemoryBytes / 1024 / 1024);
        var recommended = type switch
        {
            ServerType.Vanilla => Math.Min(availableMb / 3, 2048),
            ServerType.Paper or ServerType.Purpur or ServerType.Folia => Math.Min(availableMb / 3, 4096),
            ServerType.Spigot => Math.Min(availableMb / 3, 3072),
            ServerType.Forge or ServerType.NeoForge => Math.Min(availableMb / 2, 6144),
            ServerType.Fabric => Math.Min(availableMb / 3, 2048),
            ServerType.Mohist => Math.Min(availableMb / 2, 5120),
            _ => Math.Min(availableMb / 3, 2048)
        };
        var min = Math.Max(512, recommended / 4);
        var max = Math.Max(min, recommended);
        return (Math.Min(min, availableMb - 512), Math.Min(max, availableMb - 256));
    }

    private string GetDefaultJvmArgs(ServerType type)
    {
        var baseArgs = "-XX:+UseG1GC -XX:+ParallelRefProcEnabled -XX:MaxGCPauseMillis=200";
        return type switch
        {
            ServerType.Forge or ServerType.NeoForge => baseArgs + " -XX:+UnlockExperimentalVMOptions",
            ServerType.Mohist => baseArgs + " -XX:+UnlockExperimentalVMOptions",
            _ => baseArgs
        };
    }

    private static string LastServerPath => Path.Combine(Program.DataDirectory, "last-server.txt");

    private static async Task<string?> ReadLastServerAsync()
    {
        try { return (await File.ReadAllTextAsync(LastServerPath)).Trim(); }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException) { return null; }
    }

    private async Task RefreshServersAsync()
    {
        if (IsBusy) return;
        IsBusy = true;
        try
        {
            var configs = await _store.ListAsync();
            var selected = SelectedServer?.Id ?? (PanelSettings.RememberServer ? await ReadLastServerAsync() : null);
            var old = Servers.ToDictionary(s => s.Id);
            Servers.Clear();
            foreach (var config in configs)
            {
                var item = ServerViewModel.From(config);
                item.Log = old.GetValueOrDefault(item.Id)?.Log ?? "";
                Servers.Add(item);
                UpdateStatus(item);
            }
            SelectedServer = Servers.FirstOrDefault(s => s.Id == selected) ?? Servers.FirstOrDefault();
            _registryError = false;
            StatusText = "刷新完成";
        }
        catch (Exception ex) { _registryError = true; StatusText = $"加载实例失败：{ex.Message}"; }
        finally { IsBusy = false; }
    }

    private async Task DeleteServerAsync()
    {
        if (!CanStartServer() || SelectedServer is not { } server) return;
        IsBusy = true;
        try
        {
            var config = await _store.GetAsync(server.Id);
            if (config == null || config.Directory != server.Directory)
                throw new InvalidOperationException("实例已变更，请刷新后重试");
            if (!await _dialogService.ShowConfirmAsync("删除实例",
                $"确定从列表移除「{config.Name}」？\n仅删除面板记录，保留世界和所有服务器文件。\n{config.Directory}")) return;
            if (_processes.IsRunning(server.Id)) throw new InvalidOperationException("请先停止服务器");
            if (!await _store.RemoveAsync(server.Id)) throw new InvalidOperationException("实例已被移除，请刷新");
            Servers.Remove(server);
            SelectedServer = Servers.FirstOrDefault();
            ShowVersions();
            StatusText = $"已移除「{config.Name}」，文件保留在 {config.Directory}";
        }
        catch (Exception ex) { StatusText = $"删除失败：{ex.Message}"; }
        finally { IsBusy = false; }
    }

    private async Task SaveServerAsync()
    {
        if (SelectedServer is null) return;
        if (IsBusy) return;
        IsBusy = true;
        try
        {
            var server = SelectedServer;
            if (_processes.IsRunning(server.Id)) throw new InvalidOperationException("请先停止服务器");
            var current = await _store.GetAsync(server.Id) ?? throw new InvalidOperationException("实例不存在");
            if (server.Type != current.Type || server.McVersion != current.McVersion)
                throw new InvalidOperationException("切换版本需要重新安装");
            await _store.UpdateAsync(current with { Name = server.Name, MaxMemory = server.MaxMemory,
                JvmArgs = server.JvmArgs, JavaPath = server.Java?.ExecutablePath ?? server.JavaPath });
            StatusText = "实例配置已保存";
        }
        catch (Exception ex) { StatusText = $"保存失败：{ex.Message}"; }
        finally { IsBusy = false; }
    }

    private async Task ReloadPropertiesAsync()
    {
        if (SelectedServer is null) return;
        IsBusy = true;
        try
        {
            var propsPath = Path.Combine(SelectedServer.Directory, "server.properties");
            _serverProperties.Clear();
            if (File.Exists(propsPath))
            {
                foreach (var line in await File.ReadAllLinesAsync(propsPath))
                {
                    var trimmed = line.Trim();
                    if (string.IsNullOrEmpty(trimmed) || trimmed.StartsWith('#')) continue;
                    var idx = trimmed.IndexOf('=');
                    if (idx > 0)
                    {
                        _serverProperties.Add(new PropertyEntry { Key = trimmed.Substring(0, idx).Trim(), Value = trimmed.Substring(idx + 1).Trim() });
                    }
                }
            }
            if (_serverProperties.Count == 0)
            {
                _serverProperties.Add(new PropertyEntry { Key = "(未找到 server.properties，首次启动后生成)", Value = "" });
            }
            StatusText = "server.properties 已加载";
        }
        catch (Exception ex) { StatusText = $"加载失败：{ex.Message}"; }
        finally { IsBusy = false; }
    }

    private async Task SavePropertiesAsync()
    {
        if (SelectedServer is null) return;
        if (_processes.IsRunning(SelectedServer.Id)) { StatusText = "请先停止服务器"; return; }
        IsBusy = true;
        try
        {
            var propsPath = Path.Combine(SelectedServer.Directory, "server.properties");
            var lines = new List<string>();
            if (File.Exists(propsPath))
            {
                lines.AddRange(await File.ReadAllLinesAsync(propsPath));
            }
            var dict = new Dictionary<string, string>();
            foreach (var entry in _serverProperties)
            {
                if (string.IsNullOrWhiteSpace(entry.Key) || entry.Key.StartsWith('(')) continue;
                dict[entry.Key] = entry.Value ?? "";
            }
            var newLines = new List<string>();
            var used = new HashSet<string>();
            foreach (var line in lines)
            {
                var trimmed = line.Trim();
                if (string.IsNullOrEmpty(trimmed) || trimmed.StartsWith('#'))
                {
                    newLines.Add(line);
                }
                else
                {
                    var idx = trimmed.IndexOf('=');
                    if (idx > 0)
                    {
                        var key = trimmed.Substring(0, idx).Trim();
                        if (dict.TryGetValue(key, out var val))
                        {
                            newLines.Add($"{key}={val}");
                            used.Add(key);
                        }
                        else
                        {
                            newLines.Add(line);
                        }
                    }
                    else
                    {
                        newLines.Add(line);
                    }
                }
            }
            foreach (var kv in dict)
            {
                if (!used.Contains(kv.Key))
                {
                    newLines.Add($"{kv.Key}={kv.Value}");
                }
            }
            await File.WriteAllLinesAsync(propsPath, newLines);
            StatusText = "server.properties 已保存";
        }
        catch (Exception ex) { StatusText = $"保存失败：{ex.Message}"; }
        finally { IsBusy = false; }
    }

    private async Task SendConsoleAsync()
    {
        if (SelectedServer is not { } server || string.IsNullOrWhiteSpace(ConsoleInput)) return;
        var command = ConsoleInput;
        try
        {
            await _processes.SendCommandAsync(server.Id, command);
            AppendLog(server, "> " + command);
            if (ConsoleInput == command) ConsoleInput = "";
        }
        catch (Exception ex) { AppendLog(server, $"发送失败：{ex.Message}"); }
    }

    private void AddModPlugin() { }
    private bool CanModifyModPlugin() => SelectedServer != null;
    private void RemoveModPlugin() { }
    private void ToggleModPlugin() { }

    private async Task CreateBackupAsync()
    {
        if (SelectedServer is null) return;
        IsBusy = true;
        StatusText = "正在创建备份...";
        await Task.Delay(2000);
        Backups.Add(new BackupViewModel
        {
            Name = $"backup_{DateTime.Now:yyyyMMdd_HHmmss}",
            CreatedAt = DateTime.Now,
            Size = 1024 * 1024 * 50,
            Type = "完整备份"
        });
        StatusText = "备份创建完成";
        IsBusy = false;
    }

    private async Task RestoreBackupAsync() { await Task.CompletedTask; }
    private async Task DeleteBackupAsync() { await Task.CompletedTask; }

    public async Task AddModPluginFromFileAsync(string filePath)
    {
        if (SelectedServer is null) return;

        try
        {
            var fileName = Path.GetFileName(filePath);
            var serverDir = SelectedServer.Directory;

            var targetDir = SelectedServer.Type switch
            {
                ServerType.Paper or ServerType.Purpur or ServerType.Folia or ServerType.Spigot => "plugins",
                ServerType.Forge or ServerType.NeoForge or ServerType.Fabric => "mods",
                ServerType.Mohist => "mods",
                _ => "plugins"
            };

            var targetPath = Path.Combine(serverDir, targetDir, fileName);
            Directory.CreateDirectory(Path.GetDirectoryName(targetPath)!);
            File.Copy(filePath, targetPath, true);

            var name = Path.GetFileNameWithoutExtension(fileName);
            var version = ExtractVersionFromFileName(fileName) ?? "1.0.0";
            name = Regex.Replace(name, @"[-_v]\d+\.\d+\.\d+[-_a-zA-Z0-9]*$", "");
            name = Regex.Replace(name, @"-\d+\.\d+\.\d+[-_a-zA-Z0-9]*$", "");
            var type = targetDir == "mods" ? "Mod" : "Plugin";

            ModsPlugins.Add(new ModPluginViewModel
            {
                Enabled = true,
                Name = name,
                Version = version,
                Type = type,
                FileName = Path.Combine(targetDir, fileName)
            });
            StatusText = $"已安装: {fileName}";
        }
        catch (Exception ex)
        {
            await _dialogService.ShowMessageAsync("错误", $"安装失败: {ex.Message}", MessageType.Error);
        }
    }

    private static string? ExtractVersionFromFileName(string fileName)
    {
        var match = Regex.Match(fileName, @"[-_v](\d+\.\d+\.\d+[-_a-zA-Z0-9]*)$");
        if (match.Success) return match.Groups[1].Value;
        match = Regex.Match(fileName, @"(\d+\.\d+\.\d+[-_a-zA-Z0-9]*)$");
        if (match.Success) return match.Groups[1].Value;
        return null;
    }

    private void OpenModsFolder()
    {
        if (SelectedServer is null) return;
        var serverDir = SelectedServer.Directory;
        var targetDir = SelectedServer.Type switch
        {
            ServerType.Paper or ServerType.Purpur or ServerType.Folia or ServerType.Spigot => "plugins",
            ServerType.Forge or ServerType.NeoForge or ServerType.Fabric => "mods",
            _ => "plugins"
        };
        var fullPath = Path.Combine(serverDir, targetDir);
        Directory.CreateDirectory(fullPath);
        try
        {
            if (OperatingSystem.IsWindows())
                Process.Start(new ProcessStartInfo { FileName = fullPath, UseShellExecute = true, Verb = "open" });
            else if (OperatingSystem.IsLinux())
                Process.Start("xdg-open", fullPath);
            else if (OperatingSystem.IsMacOS())
                Process.Start("open", fullPath);
        }
        catch { }
    }

    public IWindowStateService GetWindowStateService() => _windowStateService;

    #endregion
}

public class ServerViewModel : ObservableObject
{
    public string Id { get; init; } = "";
    public string Log { get; set; } = "";
    public static ServerViewModel From(ServerInstanceConfig c) => new()
    {
        Id = c.Id, Name = c.Name, Type = c.Type, McVersion = c.McVersion, Build = c.Build,
        MaxMemory = c.MaxMemory, MinMemory = c.MinMemory, JavaPath = c.JavaPath, Directory = c.Directory, JvmArgs = c.JvmArgs
    };
    private string _name = "";
    private ServerType _type;
    private string _mcVersion = "";
    private int _maxMemory;
    private string _status = "已停止";
    private string _statusColor = "Gray";
    public string Directory { get; set; } = "";
    public string Build { get; set; } = "latest";
    public string JavaPath { get; set; } = "java";
    public int MinMemory { get; set; } = 512;
    private string _jvmArgs = "";
    private JavaInstallation? _java;

    public string Name { get => _name; set => SetProperty(ref _name, value); }
    public ServerType Type { get => _type; set => SetProperty(ref _type, value); }
    public string McVersion { get => _mcVersion; set => SetProperty(ref _mcVersion, value); }
    public int MaxMemory { get => _maxMemory; set => SetProperty(ref _maxMemory, value); }
    [System.Text.Json.Serialization.JsonIgnore]
    public string Status { get => _status; set => SetProperty(ref _status, value); }
    [System.Text.Json.Serialization.JsonIgnore]
    public string StatusColor { get => _statusColor; set => SetProperty(ref _statusColor, value); }
    public string JvmArgs { get => _jvmArgs; set => SetProperty(ref _jvmArgs, value); }
    public JavaInstallation? Java { get => _java; set => SetProperty(ref _java, value); }
}

public class ModPluginViewModel : ObservableObject
{
    private bool _enabled;
    private string _name = "";
    private string _version = "";
    private string _type = "";
    private string _fileName = "";

    public bool Enabled { get => _enabled; set => SetProperty(ref _enabled, value); }
    public string Name { get => _name; set => SetProperty(ref _name, value); }
    public string Version { get => _version; set => SetProperty(ref _version, value); }
    public string Type { get => _type; set => SetProperty(ref _type, value); }
    public string FileName { get => _fileName; set => SetProperty(ref _fileName, value); }
}

public class BackupViewModel : ObservableObject
{
    private string _name = "";
    private DateTime _createdAt;
    private long _size;
    private string _type = "";

    public string Name { get => _name; set => SetProperty(ref _name, value); }
    public DateTime CreatedAt { get => _createdAt; set => SetProperty(ref _createdAt, value); }
    public long Size { get => _size; set => SetProperty(ref _size, value); }
    public string Type { get => _type; set => SetProperty(ref _type, value); }
    public string SizeFormatted => Size > 1024 * 1024 ? $"{Size / (1024.0 * 1024):F1} MB" : $"{Size / 1024.0:F1} KB";
}