using System.ComponentModel;
using System.Text;
using ModelContextProtocol.Server;

namespace PCL.Server.Mcp.Tools;

[McpServerToolType]
public sealed class ConfigTools(McpRuntime runtime)
{
    [McpServerTool(Name = "update_server_settings"), Description("修改实例的内存、JVM 参数、Java 路径或显示名称。仅更新注册配置，重启服务器后生效。")]
    public async Task<string> UpdateSettings(
        [Description("实例名称或 ID")] string server,
        [Description("最大内存 MiB，0 表示不修改")] int maxMemory = 0,
        [Description("最小内存 MiB，0 表示不修改")] int minMemory = 0,
        [Description("额外 JVM 参数，空字符串表示不修改")] string jvmArgs = "",
        [Description("Java 可执行路径或 auto，空字符串表示不修改")] string javaPath = "",
        [Description("新的显示名称，空字符串表示不修改")] string newName = "",
        CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";

        var max = maxMemory > 0 ? maxMemory : config.MaxMemory;
        var min = minMemory > 0 ? minMemory : config.MinMemory;
        if (min < 256 || max < min || max > 65536) return $"内存参数无效：min={min}, max={max}（要求 256 ≤ min ≤ max ≤ 65536）。";
        if (!string.IsNullOrWhiteSpace(newName) &&
            (newName.IndexOfAny(Path.GetInvalidFileNameChars()) >= 0 || newName is "." or ".."))
            return "新名称含非法字符。";

        var updated = config with
        {
            MaxMemory = max,
            MinMemory = min,
            JvmArgs = string.IsNullOrWhiteSpace(jvmArgs) ? config.JvmArgs : jvmArgs,
            JavaPath = string.IsNullOrWhiteSpace(javaPath) ? config.JavaPath : javaPath,
            Name = string.IsNullOrWhiteSpace(newName) ? config.Name : newName.Trim()
        };
        await runtime.Store.UpdateAsync(updated, ct);
        return $"已更新：\n{runtime.Describe(updated)}";
    }

    [McpServerTool(Name = "read_server_properties"), Description("读取服务器目录下的 server.properties 全文。文件可能需首次启动后才会生成。")]
    public async Task<string> ReadProperties([Description("实例名称或 ID")] string server, CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        var path = Path.Combine(config.Directory, "server.properties");
        if (!File.Exists(path)) return $"server.properties 不存在（{path}）。首次启动服务器后会自动生成。";
        return await File.ReadAllTextAsync(path, ct);
    }

    [McpServerTool(Name = "set_server_property"), Description("修改 server.properties 中的单个键值（如 server-port、online-mode、motd、max-players、view-distance、difficulty、pvp）。停服状态下修改，重启后生效。")]
    public async Task<string> SetProperty(
        [Description("实例名称或 ID")] string server,
        [Description("属性键，如 server-port / online-mode / motd")] string key,
        [Description("属性值")] string value,
        CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        if (runtime.IsRunning(config.Id)) return "请先 stop_server，再修改配置。";
        if (string.IsNullOrWhiteSpace(key) || key.IndexOfAny(['=', '\r', '\n', '\0']) >= 0)
            return "属性键无效。";
        if (value.IndexOfAny(['\r', '\n', '\0']) >= 0) return "属性值不能包含换行。";
        key = key.Trim();

        var path = Path.Combine(config.Directory, "server.properties");
        var lines = File.Exists(path) ? (await File.ReadAllLinesAsync(path, ct)).ToList() : [];
        var index = lines.FindIndex(l => !l.TrimStart().StartsWith('#') && l.Split('=', 2)[0].Trim() == key);
        if (index >= 0) lines[index] = $"{key}={value}";
        else lines.Add($"{key}={value}");
        await File.WriteAllLinesAsync(path, lines, ct);
        return $"已设置 {key}={value}（{path}）。重启服务器后生效。";
    }

    [McpServerTool(Name = "list_server_files"), Description("列出服务器目录内容（世界、插件、模组、日志、配置等），用于了解实例现状。")]
    public async Task<string> ListFiles([Description("实例名称或 ID")] string server, CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        if (!Directory.Exists(config.Directory)) return $"目录不存在：{config.Directory}";
        var sb = new StringBuilder($"目录 {config.Directory}：\n");
        foreach (var dir in Directory.EnumerateDirectories(config.Directory).Take(30))
            sb.AppendLine($"[目录] {Path.GetFileName(dir)}");
        foreach (var file in Directory.EnumerateFiles(config.Directory).Take(50))
        {
            var info = new FileInfo(file);
            sb.AppendLine($"[文件] {info.Name} ({info.Length / 1024.0:F1} KB)");
        }
        return sb.ToString();
    }
}
