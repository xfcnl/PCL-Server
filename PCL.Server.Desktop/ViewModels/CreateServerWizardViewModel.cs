using System.Collections.ObjectModel;
using System.ComponentModel;
using System.Runtime.CompilerServices;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using PCL.Server.Core.Minecraft;

namespace PCL.Server.Desktop.ViewModels;

public partial class CreateServerWizardViewModel : ObservableObject
{
    public ObservableCollection<WizardStep> Steps { get; } = new();
    public ObservableCollection<ServerTypeOption> ServerTypes { get; } = new();
    public ObservableCollection<string> McVersions { get; } = new();
    public ObservableCollection<JavaInstallationOption> JavaOptions { get; } = new();

    [ObservableProperty]
    private int _currentStepIndex = 0;

    [ObservableProperty]
    private object? _currentStepView;

    // 表单数据
    [ObservableProperty]
    private string _serverName = "";

    [ObservableProperty]
    private ServerTypeOption? _selectedServerType;

    [ObservableProperty]
    private string _selectedMcVersion = "";

    [ObservableProperty]
    private string _buildVersion = "latest";

    [ObservableProperty]
    private int _maxMemory = 2048;

    [ObservableProperty]
    private int _minMemory = 512;

    [ObservableProperty]
    private string _jvmArgs = "-XX:+UseG1GC -XX:+ParallelRefProcEnabled -XX:MaxGCPauseMillis=200";

    [ObservableProperty]
    private JavaInstallationOption? _selectedJava;

    [ObservableProperty]
    private string _serverDirectory = "";

    [ObservableProperty]
    private bool _autoStart = false;

    public bool CanGoPrevious => CurrentStepIndex > 0;
    public bool CanGoNext => CurrentStepIndex < Steps.Count - 1;
    public bool IsLastStep => CurrentStepIndex == Steps.Count - 1;

    public event Action<ServerCreateResult?>? Completed;
    public Func<Task>? PickDirectoryAsync { get; set; }
    private readonly Core.ServerTypes.IServerTypeResolverFactory _resolvers;
    private CancellationTokenSource? _pending;
    [ObservableProperty] private string _versionStatus = "";

    public CreateServerWizardViewModel(Core.ServerTypes.IServerTypeResolverFactory resolvers)
    {
        _resolvers = resolvers;
        InitializeSteps();
        InitializeData();
        UpdateCurrentStepView();
    }

    private void InitializeSteps()
    {
        Steps.Add(new WizardStep { Number = 1, Title = "基本信息", IsActive = true });
        Steps.Add(new WizardStep { Number = 2, Title = "版本选择", IsActive = false });
        Steps.Add(new WizardStep { Number = 3, Title = "性能配置", IsActive = false });
        Steps.Add(new WizardStep { Number = 4, Title = "Java 环境", IsActive = false });
        Steps.Add(new WizardStep { Number = 5, Title = "确认创建", IsActive = false });
    }

    private void InitializeData()
    {
        // 服务器类型
        foreach (ServerType type in Enum.GetValues<ServerType>())
        {
            if (type == ServerType.Custom) continue;
            var meta = PCL.Server.Core.Minecraft.ServerTypes.GetMetadata(type);
            ServerTypes.Add(new ServerTypeOption
            {
                Type = type,
                Name = meta.Name,
                Description = meta.Description,
                SupportsPlugins = meta.SupportsPlugins,
                SupportsMods = meta.SupportsMods
            });
        }
        SelectedServerType = ServerTypes.FirstOrDefault(t => t.Type == ServerType.Paper);


        SetJavaOptions([]);
    }

    public void CancelLoading() => _pending?.Cancel();

    partial void OnSelectedServerTypeChanged(ServerTypeOption? value)
    {
        CancelLoading();
        McVersions.Clear();
        SelectedMcVersion = "";
        BuildVersion = "latest";
        if (value != null) _ = LoadVersionsAsync(value.Type);
    }

    private async Task LoadVersionsAsync(ServerType type)
    {
        using var source = new CancellationTokenSource();
        _pending = source;
        VersionStatus = "正在获取版本…";
        try
        {
            var versions = await _resolvers.GetResolver(type).ListMcVersionsAsync(source.Token);
            source.Token.ThrowIfCancellationRequested();
            foreach (var version in versions.Distinct()) McVersions.Add(version);
            VersionStatus = McVersions.Count == 0 ? "暂无可用版本" : "";
        }
        catch (OperationCanceledException) when (source.IsCancellationRequested) { return; }
        catch (Exception) when (!source.IsCancellationRequested)
        {
            foreach (var version in PCL.Server.Core.Minecraft.ServerTypes.GetMetadata(type).SupportedMcVersions.Reverse())
                McVersions.Add(version);
            VersionStatus = "在线查询失败，显示本地版本列表";
        }
        catch (Exception) when (source.IsCancellationRequested) { return; }
        finally { if (_pending == source) _pending = null; }
        SelectedMcVersion = McVersions.FirstOrDefault() ?? "";
    }

    public void SetJavaOptions(IEnumerable<JavaInstallationOption> options)
    {
        JavaOptions.Clear();
        JavaOptions.Add(new JavaInstallationOption { Name = "系统 Java", Path = "auto", Version = "使用 PATH 中的 java" });
        foreach (var opt in options) JavaOptions.Add(opt);
        SelectedJava = JavaOptions.First();
    }

    partial void OnCurrentStepIndexChanged(int value)
    {
        OnPropertyChanged(nameof(CanGoPrevious));
        OnPropertyChanged(nameof(CanGoNext));
        OnPropertyChanged(nameof(IsLastStep));

        for (int i = 0; i < Steps.Count; i++)
            Steps[i].IsActive = i == value;

        UpdateCurrentStepView();
    }

    private void UpdateCurrentStepView()
    {
        CurrentStepView = CurrentStepIndex switch
        {
            0 => new Views.CreateServerStep1View { DataContext = this },
            1 => new Views.CreateServerStep2View { DataContext = this },
            2 => new Views.CreateServerStep3View { DataContext = this },
            3 => new Views.CreateServerStep4View { DataContext = this },
            4 => new Views.CreateServerStep5View { DataContext = this },
            _ => null
        };
    }

    [RelayCommand]
    private void ApplyPreset(string preset)
    {
        var memory = preset switch { "paper" => 4096, "forge" => 6144, "fabric" => 2048, "large" => 8192, _ => MaxMemory };
        MaxMemory = Math.Max(MinMemory, memory);
        JvmArgs = "-XX:+UseG1GC -XX:+ParallelRefProcEnabled -XX:MaxGCPauseMillis=200";
    }

    [RelayCommand]
    private void Previous() => CurrentStepIndex--;

    [RelayCommand]
    private void Next()
    {
        if (ValidateCurrentStep())
            CurrentStepIndex++;
    }

    [RelayCommand]
    private void Finish()
    {
        if (ValidateCurrentStep())
        {
            var result = new ServerCreateResult
            {
                Name = ServerName,
                Type = SelectedServerType!.Type,
                McVersion = SelectedMcVersion,
                Build = BuildVersion,
                MaxMemory = MaxMemory,
                MinMemory = MinMemory,
                JvmArgs = JvmArgs,
                JavaPath = SelectedJava?.Path ?? "auto",
                Directory = ServerDirectory,
                AutoStart = AutoStart
            };
            Completed?.Invoke(result);
        }
    }

    [RelayCommand]
    private void Cancel() => Completed?.Invoke(null!);

    [RelayCommand]
    private Task BrowseDirectory() => PickDirectoryAsync?.Invoke() ?? Task.CompletedTask;

    private bool ValidateCurrentStep()
    {
        return CurrentStepIndex switch
        {
            0 => !string.IsNullOrWhiteSpace(ServerName) && ServerName is not ("." or "..")
                && ServerName.IndexOfAny(Path.GetInvalidFileNameChars()) < 0,
            1 => SelectedServerType != null && !string.IsNullOrWhiteSpace(SelectedMcVersion),
            2 => MinMemory > 0 && MaxMemory >= MinMemory && MaxMemory >= 256,
            3 => true,
            4 => true,
            _ => true
        };
    }
}

public class WizardStep : INotifyPropertyChanged
{
    private bool _isActive;
    public int Number { get; set; }
    public string Title { get; set; } = "";
    public bool IsActive { get => _isActive; set { _isActive = value; OnPropertyChanged(); } }
    public event PropertyChangedEventHandler? PropertyChanged;
    protected void OnPropertyChanged([CallerMemberName] string? name = null) => PropertyChanged?.Invoke(this, new PropertyChangedEventArgs(name));
}

public class ServerTypeOption
{
    public ServerType Type { get; set; }
    public string Name { get; set; } = "";
    public string Description { get; set; } = "";
    public bool SupportsPlugins { get; set; }
    public bool SupportsMods { get; set; }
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
    public int MaxMemory { get; set; }
    public int MinMemory { get; set; }
    public string JvmArgs { get; set; } = "";
    public string JavaPath { get; set; } = "";
    public string Directory { get; set; } = "";
    public bool AutoStart { get; set; }
}