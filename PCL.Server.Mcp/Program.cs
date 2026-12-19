using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;
using PCL.Server.Core;
using PCL.Server.Core.Download;
using PCL.Server.Core.Instance;
using PCL.Server.Core.Launch;
using PCL.Server.Core.ServerTypes;
using PCL.Server.Mcp;

var builder = Host.CreateApplicationBuilder(args);

// stdio 传输占用 stdout，所有日志必须走 stderr。
builder.Logging.ClearProviders();
builder.Logging.AddConsole(options => options.LogToStandardErrorThreshold = LogLevel.Trace);
builder.Logging.SetMinimumLevel(LogLevel.Warning);

// 与桌面端共用 %LOCALAPPDATA%\PCL.Server\servers_config.json；
// 设置 PCL_DESKTOP_DATA 可切换到隔离数据目录（测试用）。
var dataDir = Environment.GetEnvironmentVariable("PCL_DESKTOP_DATA");
builder.Services.AddPCLServerCore(indexPath: string.IsNullOrWhiteSpace(dataDir)
    ? null
    : Path.Combine(dataDir, "servers_config.json"));
builder.Services.AddSingleton(sp => new McpRuntime(
    sp.GetRequiredService<IInstanceStore>(),
    sp.GetRequiredService<IProcessManager>(),
    sp.GetRequiredService<ServerLauncher>(),
    sp.GetRequiredService<IServerTypeResolverFactory>(),
    sp,
    dataDir));
builder.Services
    .AddMcpServer()
    .WithStdioServerTransport()
    .WithToolsFromAssembly();

await builder.Build().RunAsync();
