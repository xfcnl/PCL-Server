using System;
using System.Linq;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Controls.ApplicationLifetimes;
using Avalonia.Markup.Xaml;
using Microsoft.Extensions.DependencyInjection;
using PCL.Server.Desktop.Services;

namespace PCL.Server.Desktop;

public partial class App : Application
{
    public IServiceProvider? Services { get; private set; }
    private ITrayService? _trayService;

    public override void Initialize()
    {
        AvaloniaXamlLoader.Load(this);
    }

    public override void OnFrameworkInitializationCompleted()
    {
        if (ApplicationLifetime is not IClassicDesktopStyleApplicationLifetime desktop)
        {
            base.OnFrameworkInitializationCompleted();
            return;
        }

        // Configure shutdown mode to prevent exit when main window closes
        desktop.ShutdownMode = ShutdownMode.OnExplicitShutdown;

        var args = desktop.Args ?? Array.Empty<string>();
        var minimized = args.Contains("--minimized");

        var provider = Program.BuildServices();
        Services = provider;
        desktop.Exit += (_, _) => provider.Dispose();

        var mainWindow = Services.GetRequiredService<MainWindow>();
        mainWindow.DataContext = Services.GetRequiredService<MainViewModel>();
        desktop.MainWindow = mainWindow;

        // Initialize tray service
        _trayService = Services.GetRequiredService<ITrayService>();
        _trayService.Initialize();
        _trayService.ShowRequested += () =>
        {
            if (mainWindow.IsVisible)
            {
                mainWindow.Activate();
                mainWindow.WindowState = WindowState.Normal;
            }
            else
            {
                mainWindow.Show();
                mainWindow.Activate();
            }
        };
        _trayService.ExitRequested += () =>
        {
            desktop.Shutdown();
        };

        // Handle minimized startup
        if (minimized)
        {
            mainWindow.Hide();
        }
        else
        {
            mainWindow.Show();
        }

        // Override close behavior to minimize to tray instead of exit
        mainWindow.Closing += (_, e) =>
        {
            e.Cancel = true;
            mainWindow.Hide();
        };

        base.OnFrameworkInitializationCompleted();
    }
}