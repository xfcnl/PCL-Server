using System.Threading.Tasks;

namespace PCL.Server.Desktop.Services;

public interface IDialogService
{
    Task<string?> ShowFolderPickerAsync(string title);
    Task<string[]> ShowFilePickerAsync(string title, string filter);
    Task<bool> ShowConfirmAsync(string title, string message);
    Task ShowMessageAsync(string title, string message, MessageType type = MessageType.Info);
    Task<string?> ShowInputAsync(string title, string message, string defaultValue = "");
}

public enum MessageType
{
    Info,
    Warning,
    Error,
    Question
}