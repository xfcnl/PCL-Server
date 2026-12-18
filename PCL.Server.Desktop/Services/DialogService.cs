using System.Threading.Tasks;
using Avalonia.Controls;
using Avalonia.Platform.Storage;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.LogicalTree;

namespace PCL.Server.Desktop.Services;

public class DialogService : IDialogService
{
    private readonly Window _owner;

    public DialogService(Window owner)
    {
        _owner = owner;
    }

    public async Task<string?> ShowFolderPickerAsync(string title)
    {
        var options = new FolderPickerOpenOptions
        {
            Title = title,
            AllowMultiple = false
        };

        var result = await _owner.StorageProvider.OpenFolderPickerAsync(options);
        return result.Count > 0 ? result[0].Path.LocalPath : null;
    }

    public async Task<string[]> ShowFilePickerAsync(string title, string filter)
    {
        var options = new FilePickerOpenOptions
        {
            Title = title,
            AllowMultiple = true,
            FileTypeFilter = ParseFilter(filter)
        };

        var result = await _owner.StorageProvider.OpenFilePickerAsync(options);
        return result.Count > 0 ? result.Select(f => f.Path.LocalPath).ToArray() : Array.Empty<string>();
    }

    public async Task<bool> ShowConfirmAsync(string title, string message)
    {
        var dialog = new Window
        {
            Title = title,
            Width = 400,
            SizeToContent = SizeToContent.Height,
            WindowStartupLocation = WindowStartupLocation.CenterOwner,
            CanResize = false,
            Content = new StackPanel
            {
                Margin = new Avalonia.Thickness(20),
                Spacing = 16,
                Children =
                {
                    new TextBlock { Text = message, TextWrapping = TextWrapping.Wrap },
                    new StackPanel
                    {
                        Orientation = Orientation.Horizontal,
                        HorizontalAlignment = Avalonia.Layout.HorizontalAlignment.Right,
                        Spacing = 8,
                        Children =
                        {
                            new Button { Content = "取消", Classes = { "cancel" } },
                            new Button { Content = "确定", Classes = { "primary", "confirm" } }
                        }
                    }
                }
            }
        };

        var buttons = dialog.GetLogicalDescendants().OfType<Button>().ToArray();
        buttons.Single(b => b.Classes.Contains("cancel")).Click += (_, _) => dialog.Close(false);
        buttons.Single(b => b.Classes.Contains("confirm")).Click += (_, _) => dialog.Close(true);
        return await dialog.ShowDialog<bool>(_owner);
    }

    public async Task ShowMessageAsync(string title, string message, MessageType type = MessageType.Info)
    {
        var dialog = new Window
        {
            Title = title,
            Width = 400,
            Height = 180,
            WindowStartupLocation = WindowStartupLocation.CenterOwner,
            CanResize = false,
            Content = new StackPanel
            {
                Margin = new Avalonia.Thickness(20),
                Spacing = 16,
                Children =
                {
                    new TextBlock { Text = message, TextWrapping = TextWrapping.Wrap },
                    new Button
                    {
                        Content = "确定",
                        HorizontalAlignment = Avalonia.Layout.HorizontalAlignment.Right,
                        Classes = { "primary" }
                    }
                }
            }
        };

        dialog.GetLogicalDescendants().OfType<Button>().Single().Click += (_, _) => dialog.Close();
        await dialog.ShowDialog(_owner);
    }

    public async Task<string?> ShowInputAsync(string title, string message, string defaultValue = "")
    {
        var inputBox = new TextBox { Text = defaultValue, Width = 300 };
        var dialog = new Window
        {
            Title = title,
            Width = 400,
            Height = 180,
            WindowStartupLocation = WindowStartupLocation.CenterOwner,
            CanResize = false,
            Content = new StackPanel
            {
                Margin = new Avalonia.Thickness(20),
                Spacing = 16,
                Children =
                {
                    new TextBlock { Text = message, TextWrapping = TextWrapping.Wrap },
                    inputBox,
                    new StackPanel
                    {
                        Orientation = Orientation.Horizontal,
                        HorizontalAlignment = Avalonia.Layout.HorizontalAlignment.Right,
                        Spacing = 8,
                        Children =
                        {
                            new Button { Content = "取消", Classes = { "cancel" } },
                            new Button { Content = "确定", Classes = { "primary", "confirm" } }
                        }
                    }
                }
            }
        };

        var buttons = dialog.GetLogicalDescendants().OfType<Button>().ToArray();
        buttons.Single(b => b.Classes.Contains("cancel")).Click += (_, _) => dialog.Close();
        buttons.Single(b => b.Classes.Contains("confirm")).Click += (_, _) => dialog.Close(inputBox.Text);
        return await dialog.ShowDialog<string?>(_owner);
    }

    private static FilePickerFileType[] ParseFilter(string filter)
    {
        // 简单解析 "name|*.ext" 格式
        var parts = filter.Split('|');
        if (parts.Length >= 2)
        {
            return new[]
            {
                new FilePickerFileType(parts[0])
                {
                    Patterns = new[] { parts[1].Replace("*.", "") }
                }
            };
        }
        return new[] { FilePickerFileTypes.All };
    }
}