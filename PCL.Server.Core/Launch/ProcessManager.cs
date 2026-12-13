using System.Collections.Concurrent;
using System.Diagnostics;
using System.Text;
using Microsoft.Extensions.Logging;
using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.Launch;

public record ProcessRequest(string Id, string Executable, string WorkingDirectory,
    IReadOnlyList<string> Arguments, IReadOnlyDictionary<string, string>? Environment = null);
public record ProcessResult(int Pid, Task<int> Completion);
public record ProcessOutput(string Id, string Line, bool IsError);
public record ProcessExit(string Id, int ExitCode);

public interface IProcessManager
{
    event Action<ProcessOutput>? OutputReceived;
    event Action<ProcessExit>? Exited;
    bool IsRunning(string id);
    Task<ProcessResult> StartAsync(ProcessRequest request, CancellationToken ct = default);
    Task SendCommandAsync(string id, string command, CancellationToken ct = default);
    Task StopAsync(string id, TimeSpan gracefulTimeout, CancellationToken ct = default);
}

/// <summary>每个实例独立持有进程、输入队列和目录锁。退出任务在双流排空后完成。</summary>
public sealed class ProcessManager(ILogger<ProcessManager> logger) : IProcessManager, IDisposable, IAsyncDisposable
{
    private sealed class Run(Process process, InstanceLock lease)
    {
        public readonly Process Process = process;
        public readonly InstanceLock Lease = lease;
        public readonly SemaphoreSlim Input = new(1, 1);
        public readonly TaskCompletionSource<int> Done = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public Task? Stopping;
    }

    private readonly ConcurrentDictionary<string, Run> _runs = new();
    private readonly object _gate = new();
    private bool _disposed;
    public event Action<ProcessOutput>? OutputReceived;
    public event Action<ProcessExit>? Exited;
    public bool IsRunning(string id) => _runs.ContainsKey(id);

    public Task<ProcessResult> StartAsync(ProcessRequest request, CancellationToken ct = default)
    {
        ct.ThrowIfCancellationRequested();
        ArgumentException.ThrowIfNullOrWhiteSpace(request.Id);
        if (!Directory.Exists(request.WorkingDirectory)) throw new DirectoryNotFoundException(request.WorkingDirectory);
        var info = new ProcessStartInfo(request.Executable)
        {
            WorkingDirectory = Path.GetFullPath(request.WorkingDirectory), UseShellExecute = false, CreateNoWindow = true,
            RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true,
            StandardInputEncoding = new UTF8Encoding(false), StandardOutputEncoding = Encoding.UTF8, StandardErrorEncoding = Encoding.UTF8
        };
        foreach (var arg in request.Arguments) info.ArgumentList.Add(arg);
        if (request.Environment != null)
            foreach (var pair in request.Environment) info.Environment[pair.Key] = pair.Value;

        lock (_gate)
        {
            ObjectDisposedException.ThrowIf(_disposed, this);
            ct.ThrowIfCancellationRequested();
            if (_runs.ContainsKey(request.Id)) throw new InvalidOperationException("实例已经启动");
            var lease = InstanceLock.Acquire(info.WorkingDirectory);
            Process process;
            try { process = Process.Start(info) ?? throw new IOException("进程启动失败"); }
            catch { lease.Dispose(); throw; }
            var run = new Run(process, lease);
            _runs[request.Id] = run;
            var result = new ProcessResult(process.Id, run.Done.Task);
            _ = Task.Run(() => ObserveAsync(request.Id, run));
            return Task.FromResult(result);
        }
    }

    private void Notify<T>(Action<T>? handlers, T value)
    {
        if (handlers == null) return;
        foreach (Action<T> handler in handlers.GetInvocationList())
        {
            try { handler(value); }
            catch (Exception ex) { logger.LogWarning(ex, "进程事件处理失败"); }
        }
    }

    private async Task PumpAsync(string id, StreamReader reader, bool error)
    {
        try
        {
            while (await reader.ReadLineAsync().ConfigureAwait(false) is { } line)
                Notify(OutputReceived, new ProcessOutput(id, line, error));
        }
        catch (IOException ex) { logger.LogWarning(ex, "实例 {Id} 输出流关闭", id); }
    }

    private async Task ObserveAsync(string id, Run run)
    {
        var process = run.Process;
        var code = -1;
        try
        {
            await Task.WhenAll(process.WaitForExitAsync(), PumpAsync(id, process.StandardOutput, false),
                PumpAsync(id, process.StandardError, true)).ConfigureAwait(false);
            code = process.ExitCode;
        }
        catch (Exception ex) { logger.LogError(ex, "实例 {Id} 退出监视失败", id); }
        finally
        {
            lock (_gate)
            {
                process.Dispose();
                run.Lease.Dispose();
                _runs.TryRemove(id, out _);
            }
            Notify(Exited, new ProcessExit(id, code));
            run.Done.TrySetResult(code);
        }
    }

    public Task SendCommandAsync(string id, string command, CancellationToken ct = default)
    {
        if (string.IsNullOrWhiteSpace(command) || command.IndexOfAny(['\r', '\n', '\0']) >= 0)
            throw new ArgumentException("一次只能发送一条非空命令", nameof(command));
        lock (_gate)
        {
            if (!_runs.TryGetValue(id, out var run) || run.Stopping != null)
                throw new InvalidOperationException("实例未运行或正在停止");
            return WriteAsync(run, command, ct);
        }
    }

    private static async Task WriteAsync(Run run, string line, CancellationToken ct)
    {
        await run.Input.WaitAsync(ct).ConfigureAwait(false);
        try { await run.Process.StandardInput.WriteLineAsync(line.AsMemory(), ct).ConfigureAwait(false); }
        finally { run.Input.Release(); }
    }

    public Task StopAsync(string id, TimeSpan gracefulTimeout, CancellationToken ct = default)
    {
        ct.ThrowIfCancellationRequested();
        if (gracefulTimeout < TimeSpan.Zero || gracefulTimeout.TotalMilliseconds > int.MaxValue)
            throw new ArgumentOutOfRangeException(nameof(gracefulTimeout));
        lock (_gate)
        {
            if (!_runs.TryGetValue(id, out var run)) return Task.CompletedTask;
            // 调用方取消只结束自己的等待，已发出的停服请求仍会完成。
            run.Stopping ??= StopCoreAsync(run, gracefulTimeout);
            return run.Stopping.WaitAsync(ct);
        }
    }

    private async Task StopCoreAsync(Run run, TimeSpan timeout)
    {
        using var timer = new CancellationTokenSource(timeout);
        try
        {
            try { await WriteAsync(run, "stop", timer.Token).WaitAsync(timer.Token).ConfigureAwait(false); }
            catch (Exception ex) when (ex is IOException or InvalidOperationException) { }
            await run.Done.Task.WaitAsync(timer.Token).ConfigureAwait(false);
        }
        catch (OperationCanceledException) when (timer.IsCancellationRequested)
        {
            lock (_gate)
            {
                try { if (!run.Process.HasExited) run.Process.Kill(entireProcessTree: true); }
                catch (InvalidOperationException) { /* 进程恰好退出 */ }
            }
            await run.Done.Task.ConfigureAwait(false);
        }
    }

    public ValueTask DisposeAsync()
    {
        lock (_gate)
        {
            _disposed = true;
            return new ValueTask(Task.WhenAll(_runs.Keys.Select(id => StopAsync(id, TimeSpan.FromSeconds(30)))));
        }
    }

    public void Dispose() => DisposeAsync().AsTask().GetAwaiter().GetResult();
}
