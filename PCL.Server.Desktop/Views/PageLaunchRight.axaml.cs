using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Interactivity;
using System.ComponentModel;

namespace PCL.Server.Desktop.Views;

public partial class PageLaunchRight : UserControl
{
    private MainViewModel? _model;
    private bool _follow = true;

    public PageLaunchRight()
    {
        InitializeComponent();
        DataContextChanged += (_, _) => Bind(DataContext as MainViewModel);
        AttachedToVisualTree += (_, _) => Bind(DataContext as MainViewModel);
        DetachedFromVisualTree += (_, _) => Bind(null);
    }

    private void Bind(MainViewModel? model)
    {
        if (_model == model) return;
        if (_model != null) _model.PropertyChanged -= ModelChanged;
        _model = model;
        if (model != null) model.PropertyChanged += ModelChanged;
    }

    private void ModelChanged(object? sender, PropertyChangedEventArgs e)
    {
        if (e.PropertyName == nameof(MainViewModel.SelectedServer)) FollowLatest();
    }

    private void LogScrolled(object? sender, ScrollChangedEventArgs e)
    {
        // 区分内容增加与用户主动上滚，避免新日志打断查阅。
        if (e.ExtentDelta.Y != 0 || e.ViewportDelta.Y != 0)
        {
            if (_follow) LogScroll.ScrollToEnd();
        }
        else if (e.OffsetDelta.Y != 0)
            _follow = LogScroll.Offset.Y + LogScroll.Viewport.Height >= LogScroll.Extent.Height - 1;
        Resume.IsVisible = !_follow;
    }

    private void FollowLatest()
    {
        _follow = true;
        Resume.IsVisible = false;
        LogScroll.ScrollToEnd();
    }

    private void ResumeLog(object? sender, RoutedEventArgs e) => FollowLatest();

    private void OnConsoleInputKeyDown(object? sender, KeyEventArgs e)
    {
        if (e.Key == Key.Enter && _model is { } vm && vm.SendConsoleCommand.CanExecute(null))
        {
            vm.SendConsoleCommand.Execute(null);
            e.Handled = true;
        }
    }
}
