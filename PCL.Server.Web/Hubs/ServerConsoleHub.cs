using Microsoft.AspNetCore.SignalR;
using PCL.Server.Web.Services;

namespace PCL.Server.Web.Hubs;

public class ServerConsoleHub : Hub
{
    private readonly ConsoleService _consoleService;

    public ServerConsoleHub(ConsoleService consoleService)
    {
        _consoleService = consoleService;
    }

    public async Task Subscribe(string serverId)
    {
        await Groups.AddToGroupAsync(Context.ConnectionId, $"server_{serverId}");

        // 发送历史消息
        var history = _consoleService.GetConsoleHistory(serverId, 100);
        foreach (var msg in history)
        {
            await Clients.Caller.SendAsync("ConsoleMessage", msg);
        }

        // 订阅实时消息
        var subscription = _consoleService.Subscribe(serverId, msg =>
        {
            _ = Clients.Group($"server_{serverId}").SendAsync("ConsoleMessage", msg);
        });

        // 存储订阅以便在断开连接时释放
        Context.Items[$"sub_{serverId}"] = subscription;
    }

    public async Task Unsubscribe(string serverId)
    {
        await Groups.RemoveFromGroupAsync(Context.ConnectionId, $"server_{serverId}");

        if (Context.Items.TryGetValue($"sub_{serverId}", out var sub) && sub is IDisposable disposable)
        {
            disposable.Dispose();
            Context.Items.Remove($"sub_{serverId}");
        }
    }

    public override async Task OnDisconnectedAsync(Exception? exception)
    {
        foreach (var key in Context.Items.Keys.OfType<string>().Where(k => k.StartsWith("sub_", StringComparison.Ordinal)))
        {
            if (Context.Items[key] is IDisposable disposable)
                disposable.Dispose();
        }
        await base.OnDisconnectedAsync(exception);
    }
}