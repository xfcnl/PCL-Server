using System;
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
        BuildAvaloniaApp()
            .StartWithClassicDesktopLifetime(args);
    }

    public static AppBuilder BuildAvaloniaApp()
        => AppBuilder.Configure<App>()
            .UsePlatformDetect()
            .WithInterFont()
            .LogToTrace();

    internal static ServiceProvider BuildServices()
    {
        var services = new ServiceCollection();
        var data = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "PCL.Server");
        services.AddPCLServerCore(data, Path.Combine(data, "desktop-servers.json"));
        services.AddSingleton<MainWindow>();
        services.AddSingleton<MainViewModel>();
        services.AddSingleton<IDialogService>(sp => new DialogService(sp.GetRequiredService<MainWindow>()));
        return services.BuildServiceProvider();
    }
}