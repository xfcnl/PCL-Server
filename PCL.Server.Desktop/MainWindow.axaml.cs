using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Interactivity;

namespace PCL.Server.Desktop;

public partial class MainWindow : Window
{
    public MainWindow()
    {
        InitializeComponent();
        // Windows 保留原生可缩放边框，只将客户区扩展到系统标题栏。
        if (OperatingSystem.IsWindows())
        {
            ExtendClientAreaChromeHints = Avalonia.Platform.ExtendClientAreaChromeHints.NoChrome;
            ExtendClientAreaTitleBarHeightHint = 0;
            ExtendClientAreaToDecorationsHint = true;
        }
        else if (!OperatingSystem.IsMacOS())
        {
            SystemDecorations = SystemDecorations.BorderOnly;
        }
        WindowActions.IsVisible = !OperatingSystem.IsMacOS();
    }

    private void MoveTitle(object? sender, PointerPressedEventArgs e)
    {
        if (OperatingSystem.IsMacOS() || e.GetCurrentPoint(this).Properties.PointerUpdateKind != PointerUpdateKind.LeftButtonPressed) return;
        // 标题栏覆盖窗口上沿。边角按下应调整大小，不能启动整窗拖动。
        if (CanResize && WindowState == WindowState.Normal)
        {
            const double grip = 6;
            var point = e.GetPosition(this);
            var left = point.X < grip;
            var right = point.X >= Bounds.Width - grip;
            var top = point.Y < grip;
            if (top || left || right)
            {
                var edge = top
                    ? left ? WindowEdge.NorthWest : right ? WindowEdge.NorthEast : WindowEdge.North
                    : left ? WindowEdge.West : WindowEdge.East;
                e.Handled = true;
                BeginResizeDrag(edge, e);
                return;
            }
        }
        if (e.ClickCount == 2) ToggleMaximize();
        else BeginMoveDrag(e);
        e.Handled = true;
    }

    private void Minimize(object? sender, RoutedEventArgs e) => WindowState = WindowState.Minimized;
    private void Maximize(object? sender, RoutedEventArgs e) => ToggleMaximize();
    private void ToggleMaximize() => WindowState = WindowState == WindowState.Maximized
        ? WindowState.Normal : WindowState.Maximized;
    private void CloseWindow(object? sender, RoutedEventArgs e) => Close();

    private void OnModsDragOver(object? sender, DragEventArgs e)
    {
        var files = e.Data.GetFiles();
        e.DragEffects = files?.Any(f => f.Path.LocalPath.EndsWith(".jar", StringComparison.OrdinalIgnoreCase)) == true
            ? DragDropEffects.Copy : DragDropEffects.None;
        e.Handled = true;
    }

    private async void OnModsDrop(object? sender, DragEventArgs e)
    {
        if (DataContext is not MainViewModel vm || e.Data.GetFiles() is not { } files) return;
        var jars = files.Where(f => f.Path.LocalPath.EndsWith(".jar", StringComparison.OrdinalIgnoreCase)).ToList();
        if (jars.Count == 0) return;
        e.Handled = true;
        foreach (var file in jars) await vm.AddModPluginFromFileAsync(file.Path.LocalPath);
    }
}
