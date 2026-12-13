using System.Collections.Concurrent;
using PCL.Server.Core.Download;
using PCL.Server.Core.Instance;
using PCL.Server.Core.Launch;
using PCL.Server.Core.ServerTypes;
using PCL.Server.Web.Models;

namespace PCL.Server.Web.Services;

public sealed class ServerManagerService : IDisposable
{
    private readonly IInstanceStore _store;
    private readonly IProcessManager _processes;
    private readonly ServerLauncher _launcher;
    private readonly IServerDownloader _downloader;
    private readonly ConsoleService _console;
    private readonly ILogger<ServerManagerService> _logger;
    private readonly string _root;
    private readonly SemaphoreSlim _changes = new(1, 1);
    private sealed record State(ServerStatus Status, DateTime? Started = null, DateTime? Stopped = null);
    private readonly ConcurrentDictionary<string, State> _states = new();

    public ServerManagerService(IInstanceStore store, IProcessManager processes, ServerLauncher launcher,
        IServerDownloader downloader, ConsoleService console, ILogger<ServerManagerService> logger, IConfiguration configuration)
    {
        _store = store;
        _processes = processes;
        _launcher = launcher;
        _downloader = downloader;
        _console = console;
        _logger = logger;
        _root = Path.GetFullPath(Path.Combine(configuration["PCL_BASE_PATH"] ?? "/app/data", "servers"));
        _processes.OutputReceived += OnOutput;
        _processes.Exited += OnExit;
    }

    private void OnOutput(ProcessOutput output) =>
        _console.WriteConsole(output.Id, output.Line, output.IsError ? "error" : "info");

    private void OnExit(ProcessExit exit)
    {
        var status = exit.ExitCode == 0 ? ServerStatus.Stopped : ServerStatus.Error;
        _states.AddOrUpdate(exit.Id, new State(status, Stopped: DateTime.UtcNow),
            (_, old) => old with { Status = status, Stopped = DateTime.UtcNow });
        _console.WriteConsole(exit.Id, $"服务端进程退出，退出码 {exit.ExitCode}", exit.ExitCode == 0 ? "info" : "error");
    }

    private State Current(string id) => _states.GetValueOrDefault(id) ?? new State(ServerStatus.Stopped);
    private bool Active(string id) => _processes.IsRunning(id) || Current(id).Status is ServerStatus.Starting or ServerStatus.Stopping;

    private ServerDto ToDto(ServerInstanceConfig config)
    {
        var state = Current(config.Id);
        return new(config.Id, config.Name, config.Type, config.McVersion, config.Build, config.MaxMemory,
            config.MinMemory, config.JvmArgs, config.JavaPath, state.Status, state.Started, state.Stopped);
    }

    public async Task<ServerDto[]> GetAllServersAsync(CancellationToken ct) =>
        (await _store.ListAsync(ct)).Select(ToDto).ToArray();

    public async Task<ServerDto?> GetServerAsync(string id, CancellationToken ct) =>
        await _store.GetAsync(id, ct) is { } config ? ToDto(config) : null;

    public async Task<ServerActionResponse> CreateServerAsync(CreateServerRequest request, CancellationToken ct = default)
    {
        if (request.MinMemory <= 0 || request.MaxMemory < request.MinMemory || string.IsNullOrWhiteSpace(request.Name))
            return new(false, "名称或内存配置无效");
        var id = Guid.NewGuid().ToString("N")[..12];
        var directory = Path.Combine(_root, id);
        var config = new ServerInstanceConfig(id, request.Name, request.Type, request.McVersion, request.Build,
            request.MaxMemory, request.MinMemory, request.JvmArgs, request.JavaPath, directory, new(), new(), new(), new());
        try
        {
            var installed = await _downloader.DownloadAndInstallAsync(config.Type, config.McVersion, config.Build,
                directory, cancellationToken: ct, java: _launcher.ResolveJava(config.JavaPath));
            if (!installed.Success) return new(false, $"初始化失败: {installed.ErrorMessage}");
            await _store.AddAsync(config, ct);
            return new(true, "服务器创建成功", ToDto(config));
        }
        catch (Exception ex) when (ex is not OperationCanceledException)
        {
            _logger.LogError(ex, "创建实例 {Id} 失败", id);
            return new(false, "创建服务端失败，请检查日志");
        }
    }

    private async Task<ServerActionResponse> ChangeAsync(string id, Func<ServerInstanceConfig, Task<ServerActionResponse>> action)
    {
        await _changes.WaitAsync();
        try
        {
            var config = await _store.GetAsync(id);
            if (config == null) return new(false, "服务器不存在");
            if (Active(id)) return new(false, "请先停止服务器");
            return await action(config);
        }
        catch (Exception ex)
        {
            _logger.LogError(ex, "实例 {Id} 操作失败", id);
            return new(false, "实例操作失败，请检查日志");
        }
        finally { _changes.Release(); }
    }

    public Task<ServerActionResponse> UpdateServerAsync(string id, UpdateServerRequest request) => ChangeAsync(id, async current =>
    {
        if ((request.Type != null && request.Type != current.Type) ||
            (request.McVersion != null && request.McVersion != current.McVersion) ||
            (request.Build != null && request.Build != current.Build))
            return new(false, "切换服务端或版本需要重新安装");
        var updated = current with
        {
            Name = request.Name ?? current.Name, JavaPath = request.JavaPath ?? current.JavaPath,
            MaxMemory = request.MaxMemory ?? current.MaxMemory, MinMemory = request.MinMemory ?? current.MinMemory,
            JvmArgs = request.JvmArgs ?? current.JvmArgs
        };
        await _store.UpdateAsync(updated);
        return new(true, "服务器更新成功", ToDto(updated));
    });

    public Task<ServerActionResponse> DeleteServerAsync(string id, bool deleteFiles = false) => ChangeAsync(id, async config =>
    {
        if (deleteFiles && (id != Path.GetFileName(id) || id is "." or ".." ||
            Path.GetFullPath(config.Directory) != Path.Combine(_root, id)))
            return new(false, "非托管目录只能移除实例记录");
        if (!await _store.RemoveAsync(id)) return new(false, "服务器不存在");
        _states.TryRemove(id, out _);
        if (deleteFiles && Directory.Exists(config.Directory))
        {
            try { Directory.Delete(config.Directory, true); }
            catch (Exception ex) when (ex is IOException or UnauthorizedAccessException)
            {
                _logger.LogWarning(ex, "无法删除实例目录 {Id}", id);
                return new(false, "已移除实例记录，但目录未完全删除");
            }
        }
        return new(true, "服务器删除成功");
    });

    public Task<ServerActionResponse> StartServerAsync(string id) => ChangeAsync(id, async config =>
    {
        var starting = Current(id) with { Status = ServerStatus.Starting };
        _states[id] = starting;
        try
        {
            _console.ClearConsole(id);
            await _launcher.StartAsync(config);
            // 早退时不能用 Running 覆盖退出事件写入的状态。
            if (!_states.TryUpdate(id, starting with { Status = ServerStatus.Running, Started = DateTime.UtcNow }, starting))
                return new(false, "进程已退出，请查看控制台", ToDto(config));
            return new(true, "服务端进程已启动", ToDto(config));
        }
        catch
        {
            _states.TryUpdate(id, starting with { Status = ServerStatus.Error }, starting);
            throw;
        }
    });

    public async Task<ServerActionResponse> StopServerAsync(string id)
    {
        ServerInstanceConfig? config;
        Task stop;
        await _changes.WaitAsync();
        try
        {
            config = await _store.GetAsync(id);
            if (config == null) return new(false, "服务器不存在");
            var current = Current(id);
            if (current.Status != ServerStatus.Running || !_states.TryUpdate(id, current with { Status = ServerStatus.Stopping }, current))
                return new(false, "服务器未运行或正在停止");
            stop = _processes.StopAsync(id, TimeSpan.FromSeconds(30));
        }
        finally { _changes.Release(); }
        try
        {
            await stop;
            return new(true, "服务器已停止", ToDto(config));
        }
        catch (Exception ex)
        {
            _logger.LogError(ex, "停止实例 {Id} 失败", id);
            _states[id] = Current(id) with { Status = _processes.IsRunning(id) ? ServerStatus.Running : ServerStatus.Error };
            return new(false, "停止失败，请检查日志");
        }
    }

    public async Task<ServerActionResponse> RestartServerAsync(string id)
    {
        var result = await StopServerAsync(id);
        return result.Success ? await StartServerAsync(id) : result;
    }

    public Task SendCommandAsync(string id, string command) => _processes.SendCommandAsync(id, command);

    public void Dispose()
    {
        _processes.OutputReceived -= OnOutput;
        _processes.Exited -= OnExit;
    }
}
