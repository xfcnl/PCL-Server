using Avalonia;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Interactivity;
using PCL.Server.Desktop.Services;

namespace PCL.Server.Desktop;

public partial class MainWindow : Window
{
    private IWindowStateService? _windowStateService;
    private WindowStateData? _initialState;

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

        Loaded += OnLoaded;
        Closing += OnClosing;
        PositionChanged += OnPositionChanged;
        Resized += OnResized;
    }

    private void OnLoaded(object? sender, RoutedEventArgs e)
    {
        if (DataContext is MainViewModel vm)
        {
            _windowStateService = vm.GetWindowStateService();
        }

        // Restore window state
        if (_windowStateService != null)
        {
            _initialState = _windowStateService.Load();
            if (_initialState != null)
            {
                var screens = Screens.All;
                var primary = screens.FirstOrDefault(s => s.IsPrimary);
                if (primary != null)
                {
                    var workArea = primary.WorkingArea;
                    // 校验坐标：必须在主屏工作区内（留 50px 余量防止标题栏卡死）
                    var left = Math.Clamp((int)_initialState.Left, workArea.X, workArea.Right - 50);
                    var top = Math.Clamp((int)_initialState.Top, workArea.Y, workArea.Bottom - 50);
                    Position = new PixelPoint(left, top);
                }
                else
                {
                    // 兜底：屏幕中心
                    Position = new PixelPoint(100, 100);
                }
                if (_initialState.Width > 0 && _initialState.Height > 0)
                {
                    Width = Math.Clamp(_initialState.Width, MinWidth, 4000);
                    Height = Math.Clamp(_initialState.Height, MinHeight, 3000);
                }
                if (_initialState.WindowState != WindowState.Normal)
                {
                    WindowState = _initialState.WindowState;
                }
            }
        }
    }

    private void OnClosing(object? sender, WindowClosingEventArgs e)
    {
        SaveWindowState();
    }

    private void OnPositionChanged(object? sender, PixelPointEventArgs e)
    {
        // Debounced save could be implemented here
    }

    private void OnResized(object? sender, EventArgs e)
    {
        // Debounced save could be implemented here
    }

    private void SaveWindowState()
    {
        if (_windowStateService == null) return;

        var state = new WindowStateData
        {
            Width = Width,
            Height = Height,
            Left = Position.X,
            Top = Position.Y,
            WindowState = WindowState
        };

        _windowStateService.Save(state);
    }

    private void MoveTitle(object? sender, PointerPressedEventArgs e)
    {
        // 只有直接点击标题栏 Grid 背景（sender）才拖拽；点到任何子控件（按钮、文字……）直接忽略
        if (e.Source != sender) return;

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