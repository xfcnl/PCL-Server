using System;
using System.IO;
using Microsoft.Extensions.DependencyInjection;
using Avalonia;
using PCL.Server.Core;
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
                // Avalonia: 使用 TopLevel 的 UnhandledException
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

    internal static ServiceProvider BuildServices()
    {
        var services = new ServiceCollection();
        var data = DataDirectory;
        services.AddPCLServerCore(data, Path.Combine(data, "desktop-servers.json"));
        services.AddSingleton<MainWindow>();
        services.AddSingleton<MainViewModel>();
        services.AddSingleton<IDialogService>(sp => new DialogService(sp.GetRequiredService<MainWindow>()));
        return services.BuildServiceProvider();
    }
}