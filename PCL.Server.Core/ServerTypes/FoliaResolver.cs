using PCL.Server.Core.Minecraft;

namespace PCL.Server.Core.ServerTypes;

public sealed class FoliaResolver(HttpClient client, ILogger<FoliaResolver> logger)
    : PaperProjectResolver(client, logger, ServerType.Folia);
