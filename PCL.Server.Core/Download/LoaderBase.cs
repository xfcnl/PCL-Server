using System.Collections.Concurrent;
using System.Diagnostics;

namespace PCL.Server.Core.Download;

/// <summary>
/// 加载器状态
/// </summary>
public enum LoadState
{
    Waiting,
    Loading,
    Finished,
    Failed,
    Canceled
}

/// <summary>
/// 进度提供者
/// </summary>
public class ProgressProvider
{
    private readonly Action<double>? _report;
    private readonly CancellationToken _cancellationToken;

    public ProgressProvider(Action<double>? report = null, CancellationToken cancellationToken = default)
    {
        _report = report;
        _cancellationToken = cancellationToken;
    }

    public void Report(double progress) => _report?.Invoke(Math.Clamp(progress, 0, 1));

    public void Set(double progress, bool skiped = false) => Report(progress);

    public void Skip() => Report(1);

    public void Finish() => Report(1);

    public ProgressProvider SplitTo(double weight)
    {
        var current = 0.0;
        return new ProgressProvider(p =>
        {
            current = p * weight;
            _report?.Invoke(current);
        }, _cancellationToken);
    }

    public CancellationToken CancellationToken => _cancellationToken;
    public void ThrowIfCancellationRequested() => _cancellationToken.ThrowIfCancellationRequested();
}

/// <summary>
/// 基础加载器接口
/// </summary>
public interface ILoaderBase
{
    string Name { get; }
    LoadState State { get; }
    double Progress { get; }
    Exception? Error { get; }
    event Action<ILoaderBase>? StateChanged;
    event Action<ILoaderBase>? ProgressChanged;
    void Start();
    void Cancel();
    Task WaitAsync(CancellationToken cancellationToken = default);
}

/// <summary>
/// 任务加载器基类
/// </summary>
public abstract class LoaderTaskBase<TInput, TOutput> : ILoaderBase
{
    public string Name { get; }
    public LoadState State { get; protected set; } = LoadState.Waiting;
    public double Progress { get; protected set; } = 0;
    public Exception? Error { get; protected set; }
    public TInput Input { get; protected set; } = default!;
    public TOutput Output { get; protected set; } = default!;
    public bool IsForceRestarting { get; private set; }
    public bool IsCanceled => State == LoadState.Canceled;

    public event Action<ILoaderBase>? StateChanged;
    public event Action<ILoaderBase>? ProgressChanged;

    protected CancellationTokenSource _cts = new();
    protected Task? _task;

    protected LoaderTaskBase(string name)
    {
        Name = name;
    }

    public void Start(TInput input, bool isForceRestarting = false)
    {
        if (State == LoadState.Loading && !isForceRestarting)
            return;

        Input = input;
        IsForceRestarting = isForceRestarting;
        _cts.Cancel();
        _cts.Dispose();

        var newCts = new CancellationTokenSource();
        _cts = newCts;

        State = LoadState.Loading;
        Progress = 0;
        Error = null;
        OnStateChanged();

        var token = newCts.Token;
        _task = Task.Run(() => RunAsync(token));
    }

    void ILoaderBase.Start() => Start(Input);

    private async Task RunAsync(CancellationToken token)
    {
        try
        {
            var progressProvider = new ProgressProvider(p => { Progress = p; OnProgressChanged(); }, token);
            Output = await ExecuteAsync(Input, progressProvider, token);
            token.ThrowIfCancellationRequested();
            State = LoadState.Finished;
            Progress = 1;
        }
        catch (OperationCanceledException) when (token.IsCancellationRequested)
        {
            State = LoadState.Canceled;
        }
        catch (Exception ex)
        {
            Error = ex;
            State = LoadState.Failed;
        }
        finally
        {
            OnStateChanged();
        }
    }

    protected abstract Task<TOutput> ExecuteAsync(TInput input, ProgressProvider progress, CancellationToken token);

    public void Cancel()
    {
        if (State == LoadState.Loading)
        {
            _cts.Cancel();
        }
    }

    public async Task WaitAsync(CancellationToken cancellationToken = default)
    {
        if (_task is not null)
        {
            await _task.WaitAsync(cancellationToken);
        }
    }

    public void WaitForExit(TInput input, ILoaderBase? parentLoader = null, bool isForceRestarting = false)
    {
        Start(input, isForceRestarting);
        WaitAsync().GetAwaiter().GetResult();

        if (parentLoader is not null && State == LoadState.Failed)
        {
            throw Error ?? new InvalidOperationException($"加载器 {Name} 失败");
        }
    }

    protected virtual void OnStateChanged() => StateChanged?.Invoke(this);
    protected virtual void OnProgressChanged() => ProgressChanged?.Invoke(this);
}

/// <summary>
/// 组合加载器（串行/并行执行多个子加载器）
/// </summary>
public class LoaderCombo<T> : ILoaderBase
{
    public string Name { get; }
    public LoadState State { get; private set; } = LoadState.Waiting;
    public double Progress { get; private set; } = 0;
    public Exception? Error { get; private set; }
    public bool Block { get; set; } = true;
    public bool Show { get; set; } = true;
    public double ProgressWeight { get; set; } = 1;

    public IList<ILoaderBase> Loaders { get; }
    public T Output { get; private set; } = default!;

    public event Action<ILoaderBase>? StateChanged;
    public event Action<ILoaderBase>? ProgressChanged;
    public Action<LoaderCombo<T>>? StateCallback;

    private CancellationTokenSource _cts = new();
    private Task? _task;

    public LoaderCombo(string name, IEnumerable<ILoaderBase> loaders)
    {
        Name = name;
        Loaders = loaders.ToList();
        foreach (var loader in Loaders)
        {
            loader.StateChanged += OnLoaderStateChanged;
            loader.ProgressChanged += OnLoaderProgressChanged;
        }
    }

    public void Start()
    {
        if (State == LoadState.Loading) return;

        _cts.Cancel();
        _cts.Dispose();
        _cts = new CancellationTokenSource();

        State = LoadState.Loading;
        Progress = 0;
        Error = null;
        OnStateChanged();

        _task = Task.Run(async () =>
        {
            try
            {
                double totalWeight = Loaders.Sum(l => l is LoaderCombo<T> c ? c.ProgressWeight : 1);
                double completedWeight = 0;

                foreach (var loader in Loaders)
                {
                    _cts.Token.ThrowIfCancellationRequested();

                    if (loader.State != LoadState.Loading) loader.Start();
                    using var registration = _cts.Token.Register(loader.Cancel);
                    await loader.WaitAsync();
                    _cts.Token.ThrowIfCancellationRequested();

                    if (loader.State == LoadState.Failed)
                    {
                        Error = loader.Error;
                        State = LoadState.Failed;
                        break;
                    }
                    else if (loader.State == LoadState.Canceled)
                    {
                        State = LoadState.Canceled;
                        break;
                    }

                    double weight = loader is LoaderCombo<T> c ? c.ProgressWeight : 1;
                    completedWeight += weight;
                    Progress = completedWeight / totalWeight;
                    OnProgressChanged();
                }

                if (State == LoadState.Loading)
                {
                    State = LoadState.Finished;
                    Progress = 1;
                    // 从最后一个加载器获取输出
                    Output = Loaders.LastOrDefault() is LoaderTaskBase<object, T> last ? last.Output : default!;
                }
            }
            catch (OperationCanceledException)
            {
                State = LoadState.Canceled;
            }
            catch (Exception ex)
            {
                Error = ex;
                State = LoadState.Failed;
            }
            finally
            {
                OnStateChanged();
            }
        });
    }

    public void Cancel()
    {
        if (State == LoadState.Loading)
        {
            _cts.Cancel();
            foreach (var loader in Loaders)
            {
                loader.Cancel();
            }
        }
    }

    public async Task WaitAsync(CancellationToken cancellationToken = default)
    {
        if (_task is not null)
        {
            await _task.WaitAsync(cancellationToken);
        }
    }

    private void OnLoaderStateChanged(ILoaderBase loader) => OnStateChanged();
    private void OnLoaderProgressChanged(ILoaderBase loader) => OnProgressChanged();
    private void OnStateChanged()
    {
        StateChanged?.Invoke(this);
        StateCallback?.Invoke(this);
    }
    private void OnProgressChanged() => ProgressChanged?.Invoke(this);
}

/// <summary>
/// 简化的任务加载器
/// </summary>
public class LoaderTask<TInput, TOutput> : LoaderTaskBase<TInput, TOutput>
{
    private readonly Func<TInput, ProgressProvider, CancellationToken, Task<TOutput>> _execute;

    public LoaderTask(string name, Func<TInput, ProgressProvider, CancellationToken, Task<TOutput>> execute)
        : base(name)
    {
        _execute = execute;
    }

    protected override Task<TOutput> ExecuteAsync(TInput input, ProgressProvider progress, CancellationToken token)
        => _execute(input, progress, token);
}

/// <summary>
/// 工作器加载器（运行同步或异步委托）
/// </summary>
public class LoaderWorker : LoaderTaskBase<object, object>
{
    private readonly Func<CancellationToken, ProgressProvider, Task> _work;

    public LoaderWorker(string name, Func<CancellationToken, ProgressProvider, Task> work)
        : base(name)
    {
        _work = work;
    }

    protected override async Task<object> ExecuteAsync(object input, ProgressProvider progress, CancellationToken token)
    {
        await _work(token, progress);
        return new object();
    }
}

/// <summary>
/// 下载加载器
/// </summary>
public class LoaderDownload : LoaderTaskBase<IReadOnlyList<NetFile>, DownloadSummary>
{
    private readonly HttpClient _httpClient;
    private readonly int _maxConcurrency;

    public LoaderDownload(string name, IReadOnlyList<NetFile> files, int maxConcurrency = 4, HttpClient? httpClient = null)
        : base(name)
    {
        ArgumentOutOfRangeException.ThrowIfNegativeOrZero(maxConcurrency);
        Input = files;
        _maxConcurrency = maxConcurrency;
        _httpClient = httpClient ?? new HttpClient();
    }

    protected override async Task<DownloadSummary> ExecuteAsync(IReadOnlyList<NetFile> files, ProgressProvider progress, CancellationToken token)
    {
        using var semaphore = new SemaphoreSlim(_maxConcurrency);

        var tasks = files.Select(async file =>
        {
            await semaphore.WaitAsync(token);
            try
            {
                return await DownloadFileAsync(file, progress, token);
            }
            finally
            {
                semaphore.Release();
            }
        });

        var results = await Task.WhenAll(tasks);
        int succeeded = results.Count(r => r.Success);
        return new DownloadSummary(results.Length, succeeded, results.Length - succeeded, results.Sum(r => r.BytesDownloaded));
    }

    private async Task<DownloadResult> DownloadFileAsync(NetFile file, ProgressProvider progress, CancellationToken token)
    {
        // 检查文件是否已存在且通过校验
        var checkResult = file.Check.Check(file.LocalPath);
        if (checkResult is null)
        {
            return new DownloadResult(true, file.LocalPath, BytesDownloaded: 0);
        }

        Directory.CreateDirectory(Path.GetDirectoryName(Path.GetFullPath(file.LocalPath))!);

        foreach (var url in file.GetOrderedUrls())
        {
            token.ThrowIfCancellationRequested();

            var temp = file.LocalPath + $".{Guid.NewGuid():N}.part";
            try
            {
                HttpRequestMessage CreateRequest()
                {
                    var request = new HttpRequestMessage(HttpMethod.Get, url);
                    if (!string.IsNullOrEmpty(file.Referer))
                        request.Headers.Referrer = new Uri(file.Referer);
                    foreach (var header in file.Headers)
                        request.Headers.TryAddWithoutValidation(header.Key, header.Value);
                    return request;
                }

                var stopwatch = Stopwatch.StartNew();
                long downloaded = await SegmentedDownload.SaveAsync(_httpClient, CreateRequest, temp,
                    file.Check.ActualSize, !string.IsNullOrEmpty(file.Check.Hash), progress.Report, token);

                var verifyResult = file.Check.Check(temp);
                if (verifyResult is not null)
                {
                    throw new InvalidOperationException($"文件校验失败: {verifyResult}");
                }
                token.ThrowIfCancellationRequested();
                File.Move(temp, file.LocalPath, true);
                return new DownloadResult(true, file.LocalPath, BytesDownloaded: downloaded, Duration: stopwatch.Elapsed);
            }
            catch (Exception ex) when (!token.IsCancellationRequested)
            {
                Debug.WriteLine($"下载失败 ({url}): {ex.Message}");
            }
            finally { File.Delete(temp); }
        }

        throw new InvalidOperationException($"所有下载源均失败: {file.LocalName}");
    }
}

/// <summary>
/// 下载汇总
/// </summary>
public record DownloadSummary(
    int TotalFiles = 0,
    int SuccessfulFiles = 0,
    int FailedFiles = 0,
    long BytesDownloaded = 0);