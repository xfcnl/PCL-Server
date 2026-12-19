using System.Diagnostics.CodeAnalysis;
using Microsoft.Extensions.DependencyInjection;
using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public static class ServerTypeResolverFactory
{
    public const string ClientName = "ServerTypeResolver";
    public static IServiceCollection AddServerTypeResolvers(this IServiceCollection services)
    {
        services.AddHttpClient(ClientName, client =>
            client.DefaultRequestHeaders.UserAgent.ParseAdd("PCL-Server/1.0 (+https://github.com/xiaofen/PCL-Server)"));

        services.AddTransient<IServerTypeResolver>(sp => new VanillaResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<VanillaResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new PaperResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<PaperResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new PurpurResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<PurpurResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new FabricResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<FabricResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new ForgeResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<ForgeResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new NeoForgeResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<NeoForgeResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new MohistResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<MohistResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new SpigotResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<SpigotResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new FoliaResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<FoliaResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new SpongeResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<SpongeResolver>>()));
        services.AddTransient<IServerTypeResolver>(sp => new CustomResolver(
            sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName),
            sp.GetRequiredService<ILogger<CustomResolver>>()));

        services.AddTransient<IServerTypeResolverFactory, ServerTypeResolverFactoryImpl>();
        return services;
    }
}

public interface IServerTypeResolverFactory
{
    IServerTypeResolver GetResolver(ServerType type);
    IServerTypeResolver GetResolver(string typeName);
    IEnumerable<IServerTypeResolver> GetAllResolvers();
    bool TryGetResolver(ServerType type, [NotNullWhen(true)] out IServerTypeResolver? resolver);
}

internal sealed class ServerTypeResolverFactoryImpl(IEnumerable<IServerTypeResolver> resolvers) : IServerTypeResolverFactory
{
    private readonly Dictionary<ServerType, IServerTypeResolver> _resolvers = resolvers.ToDictionary(r => r.Type);
    public IServerTypeResolver GetResolver(ServerType type) => TryGetResolver(type, out var resolver)
        ? resolver : throw new NotSupportedException($"不支持的服务器类型: {type}");
    public IServerTypeResolver GetResolver(string typeName) => GetResolver(Enum.Parse<ServerType>(typeName, true));
    public IEnumerable<IServerTypeResolver> GetAllResolvers() => _resolvers.Values;
    public bool TryGetResolver(ServerType type, [NotNullWhen(true)] out IServerTypeResolver? resolver)
        => _resolvers.TryGetValue(type, out resolver);
}
