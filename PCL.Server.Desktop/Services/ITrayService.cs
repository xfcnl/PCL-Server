using System;

namespace PCL.Server.Desktop.Services;

public interface ITrayService : IDisposable
{
    void Initialize();
    void ShowWindow();
    void HideWindow();
    event Action? ShowRequested;
    event Action? ExitRequested;
    void SetToolTip(string text);
    void ShowNotification(string title, string message, NotificationType type = NotificationType.Info);
}

public enum NotificationType
{
    Info,
    Warning,
    Error,
    Success
}