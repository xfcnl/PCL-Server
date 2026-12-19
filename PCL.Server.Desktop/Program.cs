using System;
using System.IO;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Logging;
using Avalonia;
using Avalonia.Controls;
using PCL.Server.Core;
using PCL.Server.Core.Instance;
using PCL.Server.Core.Launch;
using PCL.Server.Core.Java;
using PCL.Server.Core.ServerTypes;
using PCL.Server.Desktop.Services;

namespace PCL.Server.Desktop;

internal sealed class Program
{
    [STAThread]
    public static void Main(string[] args)
    {
        AppDomain.CurrentDomain.UnhandledException += (_, e) =>
            File.AppendAllText(Path.Combine(DataDirectory, "crash.log"),
                $"[{DateTime.Now}] Unhandled: {e.ExceptionObject}\n");
        TaskScheduler.UnobservedTaskException += (_, e) =>
        {
            File.AppendAllText(Path.Combine(DataDirectory, "crash.log"),
                $"[{DateTime.Now}] Task: {e.Exception}\n");
            e.SetObserved();
        };

        BuildAvaloniaApp()
            .AfterSetup(_ =>
            {
                if (Avalonia.Application.Current is { } app)
                    app.ResourcesChanged += (_, _) => { };
            })
            .StartWithClassicDesktopLifetime(args);
    }

    public static AppBuilder BuildAvaloniaApp()
        => AppBuilder.Configure<App>()
            .UsePlatformDetect()
            .WithInterFont()
            .LogToTrace();

    internal static string DataDirectory { get; } =
        Environment.GetEnvironmentVariable("PCL_DESKTOP_DATA") is { } path && Path.IsPathFullyQualified(path)
            ? path : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "PCL.Server");

    internal static ServiceProvider BuildServices(Window? mainWindow = null)
    {
        var services = new ServiceCollection();
        var data = DataDirectory;
        services.AddPCLServerCore(data, Path.Combine(data, "desktop-servers.json"));
        services.AddSingleton<MainWindow>();
        services.AddSingleton<MainViewModel>();
        services.AddSingleton<IDialogService>(sp => new DialogService(sp.GetRequiredService<MainWindow>()));
        services.AddSingleton<ITrayService>(sp =>
        {
            var windowFactory = new Func<Window>(() => sp.GetRequiredService<MainWindow>());
            return new TrayService(
                sp.GetRequiredService<IInstanceStore>(),
                sp.GetRequiredService<IProcessManager>(),
                sp.GetRequiredService<IServerTypeResolverFactory>(),
                sp.GetRequiredService<JavaManager>(),
                windowFactory);
        });
        services.AddSingleton<IUpdateChecker>(sp =>
        {
            var logger = sp.GetRequiredService<ILogger<UpdateChecker>>();
            return new UpdateChecker(logger, "1.0.0");
        });
        services.AddSingleton<IWindowStateService>(sp => new WindowStateService(DataDirectory));
        services.AddLogging(builder => builder.AddConsole());
        return services.BuildServiceProvider();
    }
}