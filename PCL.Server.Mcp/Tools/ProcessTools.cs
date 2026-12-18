using System.ComponentModel;
using ModelContextProtocol.Server;

namespace PCL.Server.Mcp.Tools;

[McpServerToolType]
public sealed class ProcessTools(McpRuntime runtime)
{
    [McpServerTool(Name = "start_server"), Description("启动服务器实例。若尚未同意 Minecraft EULA，会先要求 accept_eula=true。目录被桌面端等其他进程占用时会明确报错。")]
    public async Task<string> StartServer(
        [Description("实例名称或 ID")] string server,
        [Description("确认已阅读并同意 https://aka.ms/MinecraftEULA ，允许写入 eula=true")] bool acceptEula = false,
        CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        if (runtime.IsRunning(config.Id)) return $"「{config.Name}」已在运行 (PID {runtime.GetPid(config.Id)})。";

        var eula = Path.Combine(config.Directory, "eula.txt");
        var agreed = File.Exists(eula) && File.ReadLines(eula)
            .Any(line => line.Trim().Equals("eula=true", StringComparison.OrdinalIgnoreCase));
        if (!agreed)
        {
            if (!acceptEula)
                return $"「{config.Name}」尚未同意 Minecraft EULA。请确认用户已阅读 https://aka.ms/MinecraftEULA 后，以 accept_eula=true 重新调用。";
            await File.AppendAllTextAsync(eula, "\neula=true\n", ct);
        }

        try
        {
            var result = await runtime.Launcher.StartAsync(config, ct);
            runtime.TrackPid(config.Id, result.Pid);
            return $"已启动「{config.Name}」，PID={result.Pid}。用 read_console 查看启动日志，用 send_command 发送指令。";
        }
        catch (Exception ex)
        {
            return $"启动失败：{ex.Message}\n若提示目录被锁定，说明该实例已被桌面端或其他进程启动，请先在那里停止。";
        }
    }

    [McpServerTool(Name = "stop_server"), Description("优雅停止服务器（发送 stop 指令，超时后强制结束）。")]
    public async Task<string> StopServer(
        [Description("实例名称或 ID")] string server,
        [Description("优雅停止等待秒数，默认 30")] int gracefulSeconds = 30,
        CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        if (!runtime.IsRunning(config.Id))
            return "该实例未由本 MCP 进程运行（已停止，或由桌面端/Web 启动，请在对应界面停止）。";
        await runtime.Processes.StopAsync(config.Id, TimeSpan.FromSeconds(Math.Clamp(gracefulSeconds, 5, 300)), ct);
        return $"已停止「{config.Name}」。";
    }

    [McpServerTool(Name = "restart_server"), Description("重启服务器实例。")]
    public async Task<string> RestartServer(
        [Description("实例名称或 ID")] string server,
        [Description("优雅停止等待秒数，默认 30")] int gracefulSeconds = 30,
        CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        if (runtime.IsRunning(config.Id))
            await runtime.Processes.StopAsync(config.Id, TimeSpan.FromSeconds(Math.Clamp(gracefulSeconds, 5, 300)), ct);
        return await StartServer(server, acceptEula: true, ct);
    }

    [McpServerTool(Name = "send_command"), Description("向运行中的服务器控制台发送一条指令（不带前导 /，例如 \"list\"、\"say 你好\"、\"op 玩家名\"）。")]
    public async Task<string> SendCommand(
        [Description("实例名称或 ID")] string server,
        [Description("控制台指令，单行")] string command,
        CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        if (!runtime.IsRunning(config.Id))
            return "该实例未由本 MCP 进程运行，无法发送指令。若由桌面端启动，请在桌面控制台操作。";
        try
        {
            await runtime.Processes.SendCommandAsync(config.Id, command, ct);
            return $"已发送：{command}\n稍后用 read_console 查看输出。";
        }
        catch (Exception ex) { return $"发送失败：{ex.Message}"; }
    }

    [McpServerTool(Name = "read_console"), Description("读取服务器控制台最近日志（默认 50 行，最多 500 行）。只有本 MCP 进程启动的实例才有日志。")]
    public async Task<string> ReadConsole(
        [Description("实例名称或 ID")] string server,
        [Description("读取行数，默认 50")] int lines = 50,
        CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        return runtime.ReadLog(config.Id, Math.Clamp(lines, 1, 500));
    }
}
