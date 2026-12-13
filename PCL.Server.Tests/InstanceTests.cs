using Newtonsoft.Json.Linq;
using PCL.Server.Core.Minecraft;
using Xunit;

namespace PCL.Server.Tests;

public sealed class InstanceTests : IDisposable
{
    private readonly DirectoryInfo _root = Directory.CreateTempSubdirectory();
    public void Dispose() => _root.Delete(true);

    private McInstance Create(string id, string? parent = null)
    {
        var dir = _root.CreateSubdirectory(Path.Combine("versions", id));
        var json = new JObject
        {
            ["id"] = id,
            ["libraries"] = new JArray(new JObject { ["name"] = id }, new JObject { ["name"] = "common" })
        };
        if (parent != null) json["inheritsFrom"] = parent;
        File.WriteAllText(Path.Combine(dir.FullName, id + ".json"), json.ToString());
        return new McInstance(id, _root.FullName);
    }

    [Fact]
    public void InheritanceUsesSiblingFoldersAndPreservesChildPriority()
    {
        Create("base");
        Create("loader", "base");
        var child = Create("child", "loader");
        Assert.Equal(new[] { "loader", "base" }, child.GetInheritanceChain());
        Assert.Equal("loader", child.InheritName);
        Assert.Equal("child", (string?)child.JsonObject["id"]);
        Assert.Equal(new[] { "child", "common", "loader", "base" },
            child.GetMergedLibraries().Select(lib => (string?)lib["name"]));
    }

    [Fact]
    public void CycleDoesNotLeavePartiallyMergedJson()
    {
        var child = Create("child", "parent");
        Create("parent", "child");
        Assert.Throws<InvalidOperationException>(() => child.GetMergedLibraries());
        Assert.Throws<InvalidOperationException>(() => child.GetMergedLibraries());
    }

    [Fact]
    public void MissingParentCanBeInstalledAndRetried()
    {
        var child = Create("child", "missing");
        Assert.Throws<InvalidOperationException>(() => child.GetMergedLibraries());
        Create("missing");
        Assert.Equal("missing", Assert.Single(child.GetInheritanceChain()));
    }

    [Fact]
    public void LockIsExclusiveAndReusable()
    {
        using (InstanceLock.Acquire(_root.FullName))
            Assert.Throws<IOException>(() => InstanceLock.Acquire(_root.FullName));
        using var reacquired = InstanceLock.Acquire(_root.FullName);
    }
}
