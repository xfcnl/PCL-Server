using Microsoft.Extensions.DependencyInjection;
using PCL.Server.Core.Download;
using PCL.Server.Core.Java;
using PCL.Server.Core.Instance;
using PCL.Server.Core.Launch;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Core;

/// <summary>
/// PCL Server Core 服务注册扩展
/// </summary>
public static class PCLServerCoreExtensions
{
    public static IServiceCollection AddPCLServerCore(this IServiceCollection services, string? basePath = null, string? indexPath = null)
    {
        services.AddSingleton<McFolderManager>(sp => new McFolderManager(basePath));
        services.AddSingleton<JavaManager>(sp => new JavaManager(basePath));
        services.AddSingleton<IInstanceStore>(_ => new InstanceStore(indexPath ?? Path.Combine(basePath ??
            Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "PCL.Server"), "servers_config.json")));
        services.AddSingleton<IProcessManager, ProcessManager>();
        services.AddSingleton<ServerLauncher>();
        services.AddServerTypeResolvers();
        services.AddTransient<IServerDownloader, ServerDownloaderV2>();

        return services;
    }
}

/// <summary>
/// 核心库版本信息
/// </summary>
public static class CoreInfo
{
    public const string Version = "1.0.0";
    public const string Name = "PCL.Server.Core";
    public const string Description = "PCL Server 核心库 - Minecraft 服务器管理核心逻辑";
}