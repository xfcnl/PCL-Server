using Avalonia;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Markup.Xaml;

namespace PCL.Server.Desktop;

public partial class MainWindow : Window
{
    public MainWindow()
    {
        InitializeComponent();
    }

    private void InitializeComponent()
    {
        AvaloniaXamlLoader.Load(this);
    }

    private void OnConsoleInputKeyDown(object? sender, KeyEventArgs e)
    {
        if (e.Key == Key.Enter && DataContext is MainViewModel vm)
        {
            vm.SendConsoleCommand.Execute(null);
            e.Handled = true;
        }
    }

    private void OnModsDragOver(object? sender, DragEventArgs e)
    {
        if (e.Data.Contains(DataFormats.Files))
        {
            var files = e.Data.GetFiles();
            if (files?.Any(f => f.Path.LocalPath.EndsWith(".jar", StringComparison.OrdinalIgnoreCase)) == true)
            {
                e.DragEffects = DragDropEffects.Copy;
                e.Handled = true;
                return;
            }
        }
        e.DragEffects = DragDropEffects.None;
        e.Handled = true;
    }

    private async void OnModsDrop(object? sender, DragEventArgs e)
    {
        if (DataContext is not MainViewModel vm) return;
        if (!e.Data.Contains(DataFormats.Files)) return;

        var files = e.Data.GetFiles();
        if (files == null) return;

        var jarFiles = files.Where(f => f.Path.LocalPath.EndsWith(".jar", StringComparison.OrdinalIgnoreCase)).ToList();
        if (jarFiles.Count == 0) return;

        e.Handled = true;
        
        foreach (var file in jarFiles)
        {
            await vm.AddModPluginFromFileAsync(file.Path.LocalPath);
        }
    }
}