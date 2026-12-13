using System.Collections.Concurrent;
using Microsoft.Extensions.Logging.Abstractions;
using Microsoft.Extensions.DependencyInjection;
using PCL.Server.Core;
using PCL.Server.Core.Instance;
using PCL.Server.Core.Launch;
using PCL.Server.Core.Minecraft;
using Xunit;

namespace PCL.Server.Tests;

public sealed class ProcessManagerTests : IDisposable
{
    private readonly DirectoryInfo _root = Directory.CreateTempSubdirectory("pcl process ");
    private static readonly TimeSpan Limit = TimeSpan.FromSeconds(15);
    public void Dispose() => _root.Delete(true);

    // 使用系统自带的命令解释器运行固定测试脚本，不依赖 Minecraft、Java 或网络。
    private ProcessRequest Fixture(string id, bool ignoreStop = false)
    {
        var dir = _root.CreateSubdirectory(id).FullName;
        var windows = OperatingSystem.IsWindows();
        var script = windows ? "fixture.cmd" : "fixture.sh";
        var content = windows
            ? "@echo off\r\necho %TEST_LABEL%\r\necho warning 1>&2\r\n:read\r\nset /p line=\r\n" +
              (ignoreStop ? "" : "if \"%line%\"==\"stop\" exit /b 0\r\n") + "echo received:%line%\r\ngoto read\r\n"
            : "echo \"$TEST_LABEL\"\necho warning >&2\nwhile IFS= read -r line; do\n" +
              (ignoreStop ? "" : "if [ \"$line\" = stop ]; then exit 0; fi\n") + "echo \"received:$line\"\ndone\n";
        File.WriteAllText(Path.Combine(dir, script), content);
        return new ProcessRequest(id, windows ? "cmd.exe" : "/bin/sh", dir,
            windows ? new[] { "/d", "/q", "/c", script } : new[] { script },
            new Dictionary<string, string> { ["TEST_LABEL"] = "ready " + id });
    }

    [Fact]
    public async Task OutputCommandsIsolationAndGracefulStop()
    {
        await using var manager = new ProcessManager(NullLogger<ProcessManager>.Instance);
        var lines = new ConcurrentQueue<ProcessOutput>();
        var exits = new ConcurrentQueue<ProcessExit>();
        var reply = new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
        manager.OutputReceived += _ => throw new InvalidOperationException("模拟订阅者失败");
        manager.OutputReceived += line =>
        {
            lines.Enqueue(line);
            if (line.Line == "received:list") reply.TrySetResult(true);
        };
        manager.Exited += exits.Enqueue;
        var first = Fixture("one");
        var run = await manager.StartAsync(first);
        await manager.StartAsync(Fixture("two"));
        Assert.True(run.Pid > 0);
        await Assert.ThrowsAsync<InvalidOperationException>(() => manager.StartAsync(first));
        await Assert.ThrowsAsync<IOException>(() => manager.StartAsync(first with { Id = "alias" }));
        await Assert.ThrowsAsync<ArgumentException>(() => manager.SendCommandAsync("one", "list\nlist"));
        await manager.SendCommandAsync("one", "list");
        await reply.Task.WaitAsync(Limit);
        await manager.StopAsync("one", TimeSpan.FromSeconds(5)).WaitAsync(Limit);
        Assert.Equal(0, await run.Completion);
        Assert.Contains(lines, x => x.Id == "one" && x.Line == "ready one" && !x.IsError);
        Assert.Contains(lines, x => x.Id == "one" && x.IsError && x.Line.Trim() == "warning");
        Assert.DoesNotContain(lines, x => x.Id == "two" && x.Line == "received:list");
        Assert.Equal(new ProcessExit("one", 0), Assert.Single(exits));
        Assert.False(manager.IsRunning("one"));
        Assert.True(manager.IsRunning("two"));
        await manager.StopAsync("two", TimeSpan.FromSeconds(5)).WaitAsync(Limit);
        using var lease = InstanceLock.Acquire(first.WorkingDirectory);
    }

    [Fact]
    public async Task TimeoutReleasesDirectoryAndAllowsRestart()
    {
        await using var manager = new ProcessManager(NullLogger<ProcessManager>.Instance);
        var request = Fixture("timeout", true);
        var run = await manager.StartAsync(request);
        await manager.StopAsync(request.Id, TimeSpan.FromMilliseconds(250)).WaitAsync(Limit);
        Assert.NotEqual(0, await run.Completion);
        var next = await manager.StartAsync(Fixture("timeout"));
        await manager.StopAsync(request.Id, TimeSpan.FromSeconds(5)).WaitAsync(Limit);
        Assert.Equal(0, await next.Completion);
    }

    [Fact]
    public async Task CoreRegistrationSharesInstancesAndDisposalStopsChildren()
    {
        var services = new ServiceCollection().AddPCLServerCore(_root.FullName);
        ProcessResult run;
        var request = Fixture("shutdown");
        await using (var provider = services.BuildServiceProvider())
        {
            var processes = provider.GetRequiredService<IProcessManager>();
            Assert.Same(processes, provider.GetRequiredService<IProcessManager>());
            Assert.Same(provider.GetRequiredService<IInstanceStore>(), provider.GetRequiredService<IInstanceStore>());
            Assert.NotNull(provider.GetRequiredService<ServerLauncher>());
            run = await processes.StartAsync(request);
        }
        Assert.Equal(0, await run.Completion.WaitAsync(Limit));
        using var lease = InstanceLock.Acquire(request.WorkingDirectory);
    }

    [Fact]
    public async Task FailedOrCanceledStartDoesNotRetainLock()
    {
        await using var manager = new ProcessManager(NullLogger<ProcessManager>.Instance);
        var request = Fixture("missing");
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => manager.StartAsync(request, new CancellationToken(true)));
        await Assert.ThrowsAsync<System.ComponentModel.Win32Exception>(() => manager.StartAsync(request with
        {
            Executable = Path.Combine(request.WorkingDirectory, "not-installed")
        }));
        Assert.False(manager.IsRunning(request.Id));
        using var lease = InstanceLock.Acquire(request.WorkingDirectory);
    }
}
