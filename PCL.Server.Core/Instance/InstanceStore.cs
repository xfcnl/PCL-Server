using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using JsonSerializer = System.Text.Json.JsonSerializer;
using PCL.Server.Core.ServerTypes;

namespace PCL.Server.Core.Instance;

public interface IInstanceStore
{
    Task<IReadOnlyList<ServerInstanceConfig>> ListAsync(CancellationToken ct = default);
    Task<ServerInstanceConfig?> GetAsync(string id, CancellationToken ct = default);
    Task AddAsync(ServerInstanceConfig config, CancellationToken ct = default);
    Task UpdateAsync(ServerInstanceConfig config, CancellationToken ct = default);
    Task<bool> RemoveAsync(string id, CancellationToken ct = default);
}

/// <summary>只管理实例索引，不删除世界文件。写入时重读磁盘，避免用旧快照覆盖其他实例。</summary>
public sealed class InstanceStore(string indexPath) : IInstanceStore
{
    private readonly string _path = Path.GetFullPath(indexPath);
    private readonly SemaphoreSlim _gate = new(1, 1);
    private static readonly JsonSerializerOptions Options = new() { WriteIndented = true };
    private static readonly StringComparer Paths = OperatingSystem.IsWindows() ? StringComparer.OrdinalIgnoreCase : StringComparer.Ordinal;

    public async Task<IReadOnlyList<ServerInstanceConfig>> ListAsync(CancellationToken ct = default)
    {
        ct.ThrowIfCancellationRequested();
        JsonArray rows;
        try
        {
            await using var stream = new FileStream(_path, FileMode.Open, FileAccess.Read,
                FileShare.Read | FileShare.Delete, 4096, FileOptions.Asynchronous);
            rows = await JsonSerializer.DeserializeAsync<JsonArray>(stream, cancellationToken: ct).ConfigureAwait(false)
                ?? throw new InvalidDataException("实例索引为空");
        }
        catch (FileNotFoundException) { return []; }
        catch (DirectoryNotFoundException) { return []; }

        var result = new List<ServerInstanceConfig>();
        foreach (var row in rows)
        {
            ct.ThrowIfCancellationRequested();
            if (row is not JsonObject obj) throw new InvalidDataException("实例格式无效");
            var item = obj.Deserialize<ServerInstanceConfig>()!;
            // 旧桌面索引没有 ID；按目录生成稳定 ID，首次成功修改时才迁移文件。
            if (!obj.ContainsKey("Id") && !string.IsNullOrWhiteSpace(item.Directory))
            {
                var key = Path.TrimEndingDirectorySeparator(Path.GetFullPath(item.Directory));
                if (OperatingSystem.IsWindows()) key = key.ToUpperInvariant();
                item = item with { Id = Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(key)))[..32] };
            }
            result.Add(item with
            {
                Properties = item.Properties ?? new(), Network = item.Network ?? new(),
                Backup = item.Backup ?? new(), Mods = item.Mods ?? new(),
                JavaPath = item.JavaPath ?? "auto", JvmArgs = item.JvmArgs ?? "", Build = item.Build ?? "latest"
            });
        }
        Validate(result);
        return result;
    }

    public async Task<ServerInstanceConfig?> GetAsync(string id, CancellationToken ct = default) =>
        (await ListAsync(ct).ConfigureAwait(false)).FirstOrDefault(c => c.Id == id);

    public Task AddAsync(ServerInstanceConfig config, CancellationToken ct = default) =>
        ChangeAsync(items => { items.Add(config); return true; }, ct);

    public Task UpdateAsync(ServerInstanceConfig config, CancellationToken ct = default) => ChangeAsync(items =>
    {
        var index = items.FindIndex(c => c.Id == config.Id);
        if (index < 0) throw new KeyNotFoundException("实例不存在");
        items[index] = config;
        return true;
    }, ct);

    public Task<bool> RemoveAsync(string id, CancellationToken ct = default) =>
        ChangeAsync(items => items.RemoveAll(c => c.Id == id) != 0, ct);

    private static void Validate(IEnumerable<ServerInstanceConfig> items)
    {
        var ids = new HashSet<string>(StringComparer.Ordinal);
        var directories = new HashSet<string>(Paths);
        foreach (var item in items)
        {
            if (string.IsNullOrWhiteSpace(item.Id) || !ids.Add(item.Id)) throw new InvalidDataException("实例 ID 为空或重复");
            if (string.IsNullOrWhiteSpace(item.Directory) || !directories.Add(Path.TrimEndingDirectorySeparator(Path.GetFullPath(item.Directory))))
                throw new InvalidDataException("实例目录为空或重复");
            if (string.IsNullOrWhiteSpace(item.Name) || string.IsNullOrWhiteSpace(item.McVersion) || !Enum.IsDefined(item.Type)
                || item.MinMemory <= 0 || item.MaxMemory < item.MinMemory)
                throw new InvalidDataException($"实例 {item.Id} 的名称、类型、版本或内存配置无效");
        }
    }

    private async Task<bool> ChangeAsync(Func<List<ServerInstanceConfig>, bool> change, CancellationToken ct)
    {
        await _gate.WaitAsync(ct).ConfigureAwait(false);
        try
        {
            Directory.CreateDirectory(Path.GetDirectoryName(_path)!);
            using var lease = File.Open(_path + ".lock", FileMode.OpenOrCreate, FileAccess.ReadWrite, FileShare.None);
            var items = (await ListAsync(ct).ConfigureAwait(false)).ToList();
            if (!change(items)) return false;
            Validate(items);
            var temp = _path + "." + Guid.NewGuid().ToString("N") + ".tmp";
            try
            {
                await using (var stream = new FileStream(temp, FileMode.CreateNew, FileAccess.Write, FileShare.None, 4096, true))
                    await JsonSerializer.SerializeAsync(stream, items, Options, ct).ConfigureAwait(false);
                ct.ThrowIfCancellationRequested();
                File.Move(temp, _path, true);
                return true;
            }
            finally { File.Delete(temp); }
        }
        finally { _gate.Release(); }
    }
}
