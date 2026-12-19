using System.Collections.Concurrent;
using System.Collections.ObjectModel;
using System.ComponentModel;
using System.Text.RegularExpressions;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using PCL.Server.Core.Minecraft;

namespace PCL.Server.Desktop.ViewModels;

/// <summary>对应 PageDownloadLeft 与 PageDownloadInstall，而非逐步创建向导。</summary>
public partial class CreateServerWizardViewModel : ObservableObject
{
    private readonly Core.ServerTypes.IServerTypeResolverFactory _resolvers;
    private CancellationTokenSource? _pending;
    private string _generatedName = "";
    private readonly ConcurrentDictionary<string, bool> _versionCompatCache = new();

    public ObservableCollection<ServerTypeOption> ServerTypes { get; } = new();
    public ObservableCollection<string> McVersions { get; } = new();
    public ObservableCollection<JavaInstallationOption> JavaOptions { get; } = new();
    public ObservableCollection<DownloadVersionGroup> VersionGroups { get; } = new();

    [ObservableProperty] private int _selectedCategory;
    [ObservableProperty] private bool _isDetailVisible;
    [ObservableProperty] private string _serverName = "";
    [ObservableProperty] private ServerTypeOption? _selectedServerType;
    [ObservableProperty] private string _selectedMcVersion = "";
    [ObservableProperty] private string _buildVersion = "latest";
    [ObservableProperty] private JavaInstallationOption? _selectedJava;
    [ObservableProperty] private string _serverDirectory = "";
    [ObservableProperty] private bool _autoStart;
    [ObservableProperty] private string _versionStatus = "正在获取版本…";
    [ObservableProperty] private bool _isLoadingVersions;

    public bool IsServerList => SelectedCategory == 0 && !IsDetailVisible;
    public bool IsCommunityNotice => SelectedCategory != 0;
    public string CommunityTitle => SelectedCategory switch { 1 => "Mod", 2 => "整合包", _ => "数据包" };
    public string CommunityNotice => SelectedCategory switch
    {
        1 => "服务端 Mod 需要与服务端核心和 MC 版本匹配。Mod 资源下载尚未接入；当前可在「原版游戏」详情中选择 Fabric、Forge、NeoForge 等服务端类型。",
        2 => "服务端整合包下载尚未接入。这里不会把客户端整合包误装成服务端。",
        _ => "数据包需要安装到指定世界的 datapacks 目录。资源浏览与世界选择尚未接入。"
    };

    public event Action<ServerCreateResult?>? Completed;
    public Func<Task>? PickDirectoryAsync { get; set; }

    public CreateServerWizardViewModel(Core.ServerTypes.IServerTypeResolverFactory resolvers)
    {
        _resolvers = resolvers;
        foreach (var type in Enum.GetValues<ServerType>())
        {
            if (type == ServerType.Custom) continue;
            var meta = PCL.Server.Core.Minecraft.ServerTypes.GetMetadata(type);
            ServerTypes.Add(new ServerTypeOption { Type = type, Name = meta.Name, Description = meta.Description,
                SupportsPlugins = meta.SupportsPlugins, SupportsMods = meta.SupportsMods });
        }
        SetJavaOptions([]);
        SelectedServerType = ServerTypes.First(t => t.Type == ServerType.Vanilla);
    }

    public void CancelLoading() => _pending?.Cancel();

    partial void OnSelectedCategoryChanged(int value)
    {
        IsDetailVisible = false; // 切分类强制回版本列表，避免与提示卡重叠
        NotifyLayout();
    }
    partial void OnIsDetailVisibleChanged(bool value)
    {
        NotifyLayout();
        if (value && !string.IsNullOrWhiteSpace(SelectedMcVersion))
            _ = RefreshCompatibilityAsync();
    }
    private void NotifyLayout()
    {
        OnPropertyChanged(nameof(IsServerList));
        OnPropertyChanged(nameof(IsCommunityNotice));
        OnPropertyChanged(nameof(CommunityTitle));
        OnPropertyChanged(nameof(CommunityNotice));
    }

    [RelayCommand]
    private void SelectCategory(string category)
    {
        if (int.TryParse(category, out var value) && value is >= 0 and <= 3) SelectedCategory = value;
    }

    partial void OnSelectedServerTypeChanged(ServerTypeOption? value)
    {
        CancelLoading();
        McVersions.Clear();
        VersionGroups.Clear();
        SelectedMcVersion = "";
        BuildVersion = "latest";
        IsDetailVisible = false; // 切类型强制回版本列表
        if (value != null) _ = LoadVersionsAsync(value.Type);
    }

    [RelayCommand]
    private async Task RefreshVersionsAsync()
    {
        if (SelectedServerType is { } type && !IsLoadingVersions) await LoadVersionsAsync(type.Type);
    }

    private async Task LoadVersionsAsync(ServerType type)
    {
        using var source = new CancellationTokenSource();
        _pending = source;
        IsLoadingVersions = true;
        VersionStatus = "正在获取版本…";
        try
        {
            var versions = await _resolvers.GetResolver(type).ListMcVersionsAsync(source.Token);
            source.Token.ThrowIfCancellationRequested();
            PopulateVersions(versions);
            VersionStatus = McVersions.Count == 0 ? "暂无可用版本" : $"共 {McVersions.Count} 个版本";
        }
        catch (OperationCanceledException) when (source.IsCancellationRequested) { return; }
        catch (Exception) when (!source.IsCancellationRequested)
        {
            PopulateVersions(PCL.Server.Core.Minecraft.ServerTypes.GetMetadata(type).SupportedMcVersions.Reverse());
            VersionStatus = "在线查询失败，显示本地版本列表";
        }
        finally
        {
            if (_pending == source) _pending = null;
            IsLoadingVersions = false;
        }
    }

    private void PopulateVersions(IEnumerable<string> source)
    {
        McVersions.Clear();
        VersionGroups.Clear();
        foreach (var version in source.Distinct()) McVersions.Add(version);
        var release = McVersions.FirstOrDefault(IsRelease);
        var preview = McVersions.FirstOrDefault(v => !IsRelease(v) && Classify(v) == VersionChannel.Preview);
        var latest = new DownloadVersionGroup("最新版本", true, ToggleGroupCommand);
        if (release != null) latest.Items.Add(new DownloadVersionItem(release, "最新正式版", SelectVersionCommand));
        if (preview != null && preview != release) latest.Items.Add(new DownloadVersionItem(preview, "最新预览版", SelectVersionCommand));
        if (latest.Items.Count > 0) VersionGroups.Add(latest);
        AddGroup("正式版", VersionChannel.Release);
        AddGroup("预览版", VersionChannel.Preview);
        AddGroup("远古版", VersionChannel.Ancient);
        AddGroup("愚人节版", VersionChannel.AprilFools);
    }

    private void AddGroup(string title, VersionChannel channel)
    {
        var items = McVersions.Where(v => Classify(v) == channel)
            .Select(v => new DownloadVersionItem(v, "", SelectVersionCommand)).ToArray();
        if (items.Length > 0) VersionGroups.Add(new DownloadVersionGroup($"{title} ({items.Length})", false, ToggleGroupCommand, items));
    }

    private static bool IsRelease(string version) => Regex.IsMatch(version, @"^\d+\.\d+(?:\.\d+)?$");
    private static VersionChannel Classify(string version)
    {
        var lower = version.ToLowerInvariant();
        if (lower.Contains("april") || lower.Contains("potato") || lower.Contains("craftmine") ||
            lower.Contains("infinite") || lower.Contains("oneblockatatime") || lower is "2.0" or "3d shareware v1.34" or "15w14a" or "23w13a_or_b")
            return VersionChannel.AprilFools;
        if (lower.StartsWith('a') || lower.StartsWith('b') || lower.StartsWith("infdev") || lower.StartsWith("c0.") || lower.StartsWith("rd-"))
            return VersionChannel.Ancient;
        return IsRelease(version) ? VersionChannel.Release : VersionChannel.Preview;
    }

    [RelayCommand]
    private void ToggleGroup(DownloadVersionGroup group) => group.IsExpanded = !group.IsExpanded;

    [RelayCommand]
    private void SelectVersion(DownloadVersionItem item)
    {
        if (!McVersions.Contains(item.Version)) return;
        SelectedMcVersion = item.Version;
        if (string.IsNullOrWhiteSpace(ServerName) || ServerName == _generatedName)
        {
            _generatedName = $"{SelectedServerType?.Name ?? "Minecraft"} {item.Version}";
            ServerName = _generatedName;
        }
        IsDetailVisible = true;
        _ = RefreshCompatibilityAsync();
    }

    [RelayCommand]
    private void BackToVersions() => IsDetailVisible = false;

    private async Task RefreshCompatibilityAsync()
    {
        if (string.IsNullOrWhiteSpace(SelectedMcVersion)) return;
        var version = SelectedMcVersion;
        foreach (var opt in ServerTypes)
        {
            var cacheKey = $"{opt.Type}:{version}";
            if (_versionCompatCache.TryGetValue(cacheKey, out var cached))
            {
                opt.IsCompatible = cached;
                continue;
            }
            try
            {
                var resolver = _resolvers.GetResolver(opt.Type);
                var versions = await resolver.ListVersionsAsync(version, CancellationToken.None);
                var compatible = versions.Count > 0;
                _versionCompatCache[cacheKey] = compatible;
                opt.IsCompatible = compatible;
            }
            catch
            {
                var meta = PCL.Server.Core.Minecraft.ServerTypes.GetMetadata(opt.Type);
                var compatible = meta.SupportedMcVersions.Contains(version);
                _versionCompatCache[cacheKey] = compatible;
                opt.IsCompatible = compatible;
            }
        }
        if (SelectedServerType is { IsCompatible: false })
            SelectedServerType = ServerTypes.FirstOrDefault(t => t.IsCompatible) ?? ServerTypes.First();
    }

    [RelayCommand]
    private Task BrowseDirectory() => PickDirectoryAsync?.Invoke() ?? Task.CompletedTask;

    public string DownloadHint
    {
        get
        {
            if (string.IsNullOrWhiteSpace(SelectedMcVersion)) return "请先选择 Minecraft 版本。";
            if (string.IsNullOrWhiteSpace(ServerName)) return "请填写服务器名称。";
            if (ServerName is "." or ".." || ServerName.IndexOfAny(Path.GetInvalidFileNameChars()) >= 0 ||
                OperatingSystem.IsWindows() && (ServerName.EndsWith('.') || ServerName.EndsWith(' '))) return "服务器名称包含无效字符。";
            if (string.IsNullOrWhiteSpace(ServerDirectory) || !Path.IsPathFullyQualified(ServerDirectory)) return "请选择有效的安装目录。";
            if (SelectedServerType is { IsCompatible: false }) return "所选服务端类型不支持该 MC 版本，请切换类型。";
            return "内存与 JVM 参数将在创建后根据设备自动配置。";
        }
    }

    public bool CanDownload => SelectedServerType != null && DownloadHint.StartsWith("内存", StringComparison.Ordinal);

    protected override void OnPropertyChanged(PropertyChangedEventArgs e)
    {
        base.OnPropertyChanged(e);
        if (e.PropertyName is nameof(ServerName) or nameof(ServerDirectory) or nameof(SelectedMcVersion) or nameof(SelectedServerType))
        {
            OnPropertyChanged(nameof(DownloadHint));
            OnPropertyChanged(nameof(CanDownload));
            DownloadCommand.NotifyCanExecuteChanged();
        }
    }

    [RelayCommand(CanExecute = nameof(CanDownload))]
    private void Download()
    {
        Completed?.Invoke(new ServerCreateResult
        {
            Name = ServerName.Trim(), Type = SelectedServerType!.Type, McVersion = SelectedMcVersion,
            Build = string.IsNullOrWhiteSpace(BuildVersion) ? "latest" : BuildVersion.Trim(),
            JavaPath = SelectedJava?.Path ?? "auto", Directory = ServerDirectory, AutoStart = AutoStart
        });
    }

    [RelayCommand]
    private void Cancel() => Completed?.Invoke(null);

    public void SetJavaOptions(IEnumerable<JavaInstallationOption> options)
    {
        JavaOptions.Clear();
        JavaOptions.Add(new JavaInstallationOption { Name = "系统 Java（自动）", Path = "auto", Version = "使用 PATH 中的 java" });
        foreach (var option in options) JavaOptions.Add(option);
        SelectedJava = JavaOptions.First();
    }
}

public enum VersionChannel { Release, Preview, Ancient, AprilFools }

public partial class DownloadVersionGroup : ObservableObject
{
    public DownloadVersionGroup(string title, bool expanded, IRelayCommand? toggleCommand = null,
        IEnumerable<DownloadVersionItem>? items = null)
    {
        Title = title; IsExpanded = expanded; ToggleCommand = toggleCommand;
        if (items != null) foreach (var item in items) Items.Add(item);
    }
    public string Title { get; }
    public ObservableCollection<DownloadVersionItem> Items { get; } = new();
    [ObservableProperty] private bool _isExpanded;
    public IRelayCommand? ToggleCommand { get; }
}

public sealed record DownloadVersionItem(string Version, string Badge, IRelayCommand? SelectCommand = null);

public partial class ServerTypeOption : ObservableObject
{
    public ServerType Type { get; set; }
    public string Name { get; set; } = "";
    public string Description { get; set; } = "";
    public bool SupportsPlugins { get; set; }
    public bool SupportsMods { get; set; }
    [ObservableProperty] private bool _isCompatible = true;
}

public class JavaInstallationOption
{
    public string Name { get; set; } = "";
    public string Path { get; set; } = "";
    public string Version { get; set; } = "";
}

public class ServerCreateResult
{
    public string Name { get; set; } = "";
    public ServerType Type { get; set; }
    public string McVersion { get; set; } = "";
    public string Build { get; set; } = "";
    public string JavaPath { get; set; } = "";
    public string Directory { get; set; } = "";
    public bool AutoStart { get; set; }
}