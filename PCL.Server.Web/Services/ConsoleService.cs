using System.Collections.Concurrent;
using Microsoft.Extensions.Logging;
using PCL.Server.Web.Models;

namespace PCL.Server.Web.Services;

public class ConsoleService
{
    private readonly ILogger<ConsoleService> _logger;
    private readonly ConcurrentDictionary<string, ConcurrentQueue<ConsoleMessageDto>> _consoles = new();
    private readonly ConcurrentDictionary<string, List<Action<ConsoleMessageDto>>> _subscribers = new();

    public ConsoleService(ILogger<ConsoleService> logger)
    {
        _logger = logger;
    }

    public void WriteConsole(string serverId, string message, string level = "info")
    {
        var dto = new ConsoleMessageDto(DateTime.UtcNow.ToString("HH:mm:ss"), level, message);

        var queue = _consoles.GetOrAdd(serverId, _ => new ConcurrentQueue<ConsoleMessageDto>());
        queue.Enqueue(dto);

        // 保持最近 1000 条
        while (queue.Count > 1000 && queue.TryDequeue(out _)) { }

        // 通知订阅者
        if (_subscribers.TryGetValue(serverId, out var subs))
        {
            foreach (var sub in subs)
            {
                try { sub(dto); } catch { }
            }
        }
    }

    public IEnumerable<ConsoleMessageDto> GetConsoleHistory(string serverId, int count = 100)
    {
        if (_consoles.TryGetValue(serverId, out var queue))
        {
            var arr = queue.ToArray();
            return arr.Length <= count ? arr : arr[^count..];
        }
        return Enumerable.Empty<ConsoleMessageDto>();
    }

    public void ClearConsole(string serverId)
    {
        if (_consoles.TryGetValue(serverId, out var queue))
        {
            while (queue.TryDequeue(out _)) { }
        }
    }

    public IDisposable Subscribe(string serverId, Action<ConsoleMessageDto> handler)
    {
        var subs = _subscribers.GetOrAdd(serverId, _ => new List<Action<ConsoleMessageDto>>());
        lock (subs) subs.Add(handler);

        return new Subscription(serverId, handler, _subscribers);
    }

    private class Subscription : IDisposable
    {
        private readonly string _serverId;
        private readonly Action<ConsoleMessageDto> _handler;
        private readonly ConcurrentDictionary<string, List<Action<ConsoleMessageDto>>> _subscribers;

        public Subscription(string serverId, Action<ConsoleMessageDto> handler, ConcurrentDictionary<string, List<Action<ConsoleMessageDto>>> subscribers)
        {
            _serverId = serverId;
            _handler = handler;
            _subscribers = subscribers;
        }

        public void Dispose()
        {
            if (_subscribers.TryGetValue(_serverId, out var subs))
            {
                lock (subs) subs.Remove(_handler);
            }
        }
    }
}