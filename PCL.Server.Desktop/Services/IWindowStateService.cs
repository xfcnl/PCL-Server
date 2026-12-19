using System;
using Avalonia.Controls;

namespace PCL.Server.Desktop.Services;

public interface IWindowStateService
{
    WindowStateData Load();
    void Save(WindowStateData state);
}

public class WindowStateData
{
    public double Width { get; set; } = 850;
    public double Height { get; set; } = 500;
    public double Left { get; set; } = -1;
    public double Top { get; set; } = -1;
    public WindowState WindowState { get; set; } = WindowState.Normal;
}