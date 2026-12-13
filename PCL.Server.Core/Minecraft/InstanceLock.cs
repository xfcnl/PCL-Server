namespace PCL.Server.Core.Minecraft;

/// <summary>在同一实例目录内串行化写操作，进程退出时由系统释放句柄。</summary>
public sealed class InstanceLock : IDisposable
{
    private readonly FileStream _handle;

    private InstanceLock(FileStream handle) => _handle = handle;

    /// <summary>目录正被其他操作占用时抛出 IOException，不等待。</summary>
    public static InstanceLock Acquire(string directory)
    {
        Directory.CreateDirectory(directory);
        var path = Path.Combine(directory, ".pcl.lock");
        return new InstanceLock(File.Open(path, FileMode.OpenOrCreate, FileAccess.ReadWrite, FileShare.None));
    }

    // 不删除锁文件，避免其他进程在不同 inode 上取得同一目录的锁。
    public void Dispose() => _handle.Dispose();
}
