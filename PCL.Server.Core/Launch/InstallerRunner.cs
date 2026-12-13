using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Core.Launch;

internal static class InstallerRunner
{
    public static async Task<InstallResult> RunAsync(ServerType type, string java, string installer, string directory, string mc, CancellationToken ct)
    {
        ct.ThrowIfCancellationRequested();
        var start = new ProcessStartInfo(java) { WorkingDirectory = directory, UseShellExecute = false,
            ArgumentList = { "-jar", Path.GetFullPath(installer) } };
        if (type == ServerType.Spigot)
        {
            start.ArgumentList.Add("--rev");
            start.ArgumentList.Add(mc);
        }
        else start.ArgumentList.Add("--installServer");
        using var process = Process.Start(start) ?? throw new IOException("无法启动安装器");
        try { await process.WaitForExitAsync(ct); }
        catch (OperationCanceledException)
        {
            if (!process.HasExited) process.Kill(entireProcessTree: true);
            await process.WaitForExitAsync();
            throw;
        }
        if (process.ExitCode != 0) return new(false, "", $"安装器退出码: {process.ExitCode}");
        var entry = FindEntry(type, directory, mc);
        return entry == null ? new(false, "", "未找到唯一的服务端入口") : new(true, entry);
    }

    public static string? FindEntry(ServerType type, string directory, string mc)
    {
        if (type == ServerType.Spigot)
        {
            var jar = Path.Combine(directory, $"spigot-{mc}.jar");
            return File.Exists(jar) ? jar : null;
        }
        var root = Path.Combine(directory, "libraries", "net", type == ServerType.Forge ? "minecraftforge" : "neoforged",
            type == ServerType.Forge || mc == "1.20.1" ? "forge" : "neoforge");
        var file = OperatingSystem.IsWindows() ? "win_args.txt" : "unix_args.txt";
        if (Directory.Exists(root))
        {
            var files = Directory.GetFiles(root, file, SearchOption.AllDirectories);
            if (files.Length > 0) return files.Length == 1 ? files[0] : null;
        }
        var jars = Directory.GetFiles(directory, "forge-*.jar").Where(p => !p.EndsWith("-installer.jar")).ToArray();
        return jars.Length == 1 ? jars[0] : null;
    }
}
