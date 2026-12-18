using System.ComponentModel;
using System.Text;
using Microsoft.Extensions.DependencyInjection;
using ModelContextProtocol.Server;
using PCL.Server.Core.Minecraft;

namespace PCL.Server.Mcp.Tools;

[McpServerToolType]
public sealed class InstanceTools(McpRuntime runtime)
{
    [McpServerTool(Name = "list_servers"), Description("列出全部 Minecraft 服务器实例：名称、ID、类型、MC 版本、目录与运行状态。")]
    public async Task<string> ListServers(CancellationToken ct = default)
    {
        var all = await runtime.Store.ListAsync(ct);
        if (all.Count == 0) return "当前没有服务器实例。可用 create_server 创建。";
        var sb = new StringBuilder();
        foreach (var s in all)
            sb.AppendLine($"- {s.Name} | {s.Type} {s.McVersion} | ID={s.Id} | {(runtime.IsRunning(s.Id) ? "运行中" : "已停止")} | {s.Directory}");
        return sb.ToString();
    }

    [McpServerTool(Name = "get_server_info"), Description("查看单个实例的完整配置与状态（可用名称或 ID）。")]
    public async Task<string> GetServerInfo([Description("实例名称或 ID")] string server, CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        return config == null ? $"找不到实例「{server}」。先用 list_servers 查看。" : runtime.Describe(config);
    }

    [McpServerTool(Name = "list_server_types"), Description("列出支持的服务端类型（Vanilla、Paper、Forge、Fabric 等）及说明。")]
    public string ListServerTypes()
    {
        var sb = new StringBuilder();
        foreach (var type in Enum.GetValues<ServerType>())
        {
            if (type == ServerType.Custom) continue;
            var meta = ServerTypes.GetMetadata(type);
            sb.AppendLine($"- {type}: {meta.Description}（插件={(meta.SupportsPlugins ? "是" : "否")}，Mod={(meta.SupportsMods ? "是" : "否")}）");
        }
        return sb.ToString();
    }

    [McpServerTool(Name = "remove_server"), Description("从面板删除实例注册记录。安全：保留服务器目录、世界存档与全部文件，仅移除列表条目。运行中的实例不能删除。")]
    public async Task<string> RemoveServer(
        [Description("实例名称或 ID")] string server,
        [Description("必须显式传 true 确认删除注册记录")] bool confirm = false,
        CancellationToken ct = default)
    {
        var config = await runtime.FindAsync(server, ct);
        if (config == null) return $"找不到实例「{server}」。";
        if (!confirm) return $"未确认。此操作只删除「{config.Name}」的注册记录，目录 {config.Directory} 与世界存档保留。确认请传 confirm=true。";
        if (runtime.IsRunning(config.Id)) return "实例正在运行，请先 stop_server。";
        var removed = await runtime.Store.RemoveAsync(config.Id, ct);
        return removed ? $"已删除注册记录：{config.Name}。目录未改动：{config.Directory}" : "删除失败，请重试。";
    }

    [McpServerTool(Name = "list_java"), Description("列出检测到的 Java 安装（版本、厂商、路径）。")]
    public async Task<string> ListJava(CancellationToken ct = default)
    {
        var java = (Core.Java.JavaManager)runtime.Services.GetRequiredService(typeof(Core.Java.JavaManager));
        await java.InitializeAsync(ct);
        if (java.JavaList.Count == 0) return "未检测到 Java。实例可使用 JavaPath=auto 依赖 PATH。";
        var sb = new StringBuilder();
        foreach (var j in java.JavaList)
            sb.AppendLine($"- {j.Vendor} {j.Version} ({j.Architecture}) | {j.ExecutablePath}");
        return sb.ToString();
    }
}
