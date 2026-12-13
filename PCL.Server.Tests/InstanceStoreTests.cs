using System.Text.Json;
using PCL.Server.Core.Instance;
using PCL.Server.Core.Minecraft;
using PCL.Server.Core.ServerTypes;
using Xunit;

namespace PCL.Server.Tests;

public sealed class InstanceStoreTests : IDisposable
{
    private readonly DirectoryInfo _root = Directory.CreateTempSubdirectory("pcl-store-");
    private string Index => Path.Combine(_root.FullName, "servers_config.json");
    private ServerInstanceConfig Config(string id) => new(id, "测试 " + id, ServerType.Paper, "1.21.1", "latest",
        2048, 512, "", "auto", Path.Combine(_root.FullName, id), new(Motd: "Hello"), new(Port: 25566),
        new(Enabled: true, Paths: ["world"]), new(Plugins: [new("Example", "example.jar")]));
    public void Dispose() => _root.Delete(true);

    [Fact]
    public async Task ConcurrentAddsRoundTripAndRemovalLeavesFilesAlone()
    {
        var store = new InstanceStore(Index);
        Assert.Empty(await store.ListAsync());
        await Task.WhenAll(Enumerable.Range(0, 10).Select(n => store.AddAsync(Config(n.ToString()))));
        var reopened = new InstanceStore(Index);
        Assert.Equal(10, (await reopened.ListAsync()).Count);
        var item = (await reopened.GetAsync("2"))!;
        Assert.Equal("Hello", item.Properties.Motd);
        Assert.Equal(25566, item.Network.Port);
        Assert.Equal("world", Assert.Single(item.Backup.Paths));
        Assert.Equal("example.jar", Assert.Single(item.Mods.Plugins).FileName);
        await reopened.UpdateAsync(item with { Name = "改名" });
        Assert.Equal("改名", (await store.GetAsync("2"))!.Name);
        Directory.CreateDirectory(item.Directory);
        Assert.True(await store.RemoveAsync(item.Id));
        Assert.False(await reopened.RemoveAsync(item.Id));
        Assert.True(Directory.Exists(item.Directory));
        Assert.Null(await reopened.GetAsync(item.Id));
        Assert.Empty(_root.GetFiles("*.tmp"));
    }

    [Fact]
    public async Task LegacyDesktopAndWebRowsAreMigratedOnlyOnWrite()
    {
        var legacy = JsonSerializer.Serialize(new object[]
        {
            new { Name = "Desktop", Directory = _root.FullName, Type = "Paper", McVersion = "1.21", MinMemory = 512, MaxMemory = 1024 },
            new { Id = "web", Name = "Web", Directory = Config("web").Directory, Type = "Vanilla", McVersion = "1.21", MinMemory = 512, MaxMemory = 1024 }
        });
        await File.WriteAllTextAsync(Index, legacy);
        var store = new InstanceStore(Index);
        var desktop = (await store.ListAsync())[0];
        Assert.NotNull(desktop.Network);
        Assert.False(string.IsNullOrWhiteSpace(desktop.Id));
        Assert.Equal(legacy, await File.ReadAllTextAsync(Index));
        await store.UpdateAsync(desktop with { MaxMemory = 4096 });
        Assert.Equal(4096, (await store.GetAsync(desktop.Id))!.MaxMemory);
        Assert.NotNull(await store.GetAsync("web"));
    }

    [Fact]
    public async Task InvalidChangesCancellationAndCorruptionCannotReplaceIndex()
    {
        var store = new InstanceStore(Index);
        await store.AddAsync(Config("a"));
        var before = await File.ReadAllTextAsync(Index);
        await Assert.ThrowsAsync<InvalidDataException>(() => store.AddAsync(Config("a")));
        await Assert.ThrowsAsync<InvalidDataException>(() => store.AddAsync(Config("b") with { Directory = Config("a").Directory }));
        await Assert.ThrowsAsync<InvalidDataException>(() => store.UpdateAsync(Config("a") with { MaxMemory = 1 }));
        await Assert.ThrowsAsync<KeyNotFoundException>(() => store.UpdateAsync(Config("missing")));
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => store.RemoveAsync("a", new CancellationToken(true)));
        Assert.Equal(before, await File.ReadAllTextAsync(Index));
        await File.WriteAllTextAsync(Index, "[");
        await Assert.ThrowsAsync<JsonException>(() => store.AddAsync(Config("c")));
        Assert.Equal("[", await File.ReadAllTextAsync(Index));
    }
}
