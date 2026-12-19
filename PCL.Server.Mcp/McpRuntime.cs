using System.Collections.Concurrent;
using System.Text;
using Microsoft.Extensions.DependencyInjection;
using PCL.Server.Core.Download;
using PCL.Server.Core.Instance;
using PCL.Server.Core.Launch;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Mcp;

/// <summary>
/// MCP 进程内的共享运行时：实例存储、进程管理、控制台环形日志。
/// 只管理由本进程启动的服务器；桌面端已启动的实例通过目录锁检测。
/// </summary>
public sealed class McpRuntime
{
    private const int MaxLogLines = 2000;
    private readonly ConcurrentDictionary<string, ConcurrentQueue<string>> _logs = new();
    private readonly ConcurrentDictionary<string, int> _pids = new();
    private readonly string _dataDir;

    public IInstanceStore Store { get; }
    public IProcessManager Processes { get; }
    public ServerLauncher Launcher { get; }
    public IServerTypeResolverFactory Resolvers { get; }
    public IServiceProvider Services { get; }
    public string DataDir => _dataDir;

    public McpRuntime(IInstanceStore store, IProcessManager processes, ServerLauncher launcher,
        IServerTypeResolverFactory resolvers, IServiceProvider services, string? dataDir = null)
    {
        Store = store;
        Processes = processes;
        Launcher = launcher;
        Resolvers = resolvers;
        Services = services;
        _dataDir = dataDir ?? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "PCL.Server");
        processes.OutputReceived += output =>
        {
            var queue = _logs.GetOrAdd(output.Id, _ => new ConcurrentQueue<string>());
            queue.Enqueue($"[{DateTime.Now:HH:mm:ss}]{(output.IsError ? " [ERR]" : "")} {output.Line}");
            while (queue.Count > MaxLogLines && queue.TryDequeue(out _)) { }
        };
        processes.Exited += exit => _pids.TryRemove(exit.Id, out _);
    }

    public IServerDownloader CreateDownloader() =>
        (IServerDownloader)Services.GetRequiredService(typeof(IServerDownloader));

    public bool IsRunning(string id) => Processes.IsRunning(id);

    public int? GetPid(string id) => _pids.TryGetValue(id, out var pid) ? pid : null;

    public void TrackPid(string id, int pid) => _pids[id] = pid;

    public string ReadLog(string id, int lines)
    {
        if (!_logs.TryGetValue(id, out var queue) || queue.IsEmpty)
            return IsRunning(id) ? "暂无日志输出。" : "本进程没有该实例的控制台日志（可能未运行，或由桌面端/Web 启动）。";
        var snapshot = queue.ToArray();
        var selected = lines >= snapshot.Length ? snapshot : snapshot[^lines..];
        return string.Join(Environment.NewLine, selected);
    }

    public async Task<ServerInstanceConfig?> FindAsync(string idOrName, CancellationToken ct = default)
    {
        var all = await Store.ListAsync(ct).ConfigureAwait(false);
        return all.FirstOrDefault(s => s.Id.Equals(idOrName, StringComparison.OrdinalIgnoreCase))
            ?? all.FirstOrDefault(s => s.Name.Equals(idOrName, StringComparison.OrdinalIgnoreCase));
    }

    public string Describe(ServerInstanceConfig config)
    {
        var running = IsRunning(config.Id);
        var pid = GetPid(config.Id);
        return new StringBuilder()
            .AppendLine($"名称: {config.Name}")
            .AppendLine($"ID: {config.Id}")
            .AppendLine($"类型: {config.Type}")
            .AppendLine($"MC 版本: {config.McVersion} (构建: {config.Build})")
            .AppendLine($"目录: {config.Directory}")
            .AppendLine($"内存: {config.MinMemory}–{config.MaxMemory} MiB")
            .AppendLine($"Java: {config.JavaPath}")
            .AppendLine($"JVM: {config.JvmArgs}")
            .AppendLine($"状态: {(running ? $"运行中 (PID {pid})" : "已停止")}")
            .ToString();
    }
}
