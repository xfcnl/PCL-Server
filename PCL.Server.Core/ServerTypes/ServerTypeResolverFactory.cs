using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public static class ServerTypeResolverFactory
{
    public const string ClientName = "ServerTypeResolver";
    public static IServiceCollection AddServerTypeResolvers(this IServiceCollection services)
    {
        services.AddHttpClient(ClientName, client =>
            client.DefaultRequestHeaders.UserAgent.ParseAdd("PCL-Server/1.0 (+https://github.com/xiaofen/PCL-Server)"));
        void Register<T>() where T : class, IServerTypeResolver
        {
            services.AddTransient<IServerTypeResolver>(sp => ActivatorUtilities.CreateInstance<T>(sp,
                sp.GetRequiredService<IHttpClientFactory>().CreateClient(ClientName)));
        }
        Register<VanillaResolver>();
        Register<PaperResolver>();
        Register<PurpurResolver>();
        Register<FabricResolver>();
        Register<ForgeResolver>();
        Register<NeoForgeResolver>();
        Register<MohistResolver>();
        Register<SpigotResolver>();
        Register<FoliaResolver>();
        Register<SpongeResolver>();
        Register<CustomResolver>();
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
