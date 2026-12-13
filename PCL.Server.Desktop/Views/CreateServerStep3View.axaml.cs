using Avalonia.Controls;
using CommunityToolkit.Mvvm.Input;
using PCL.Server.Desktop.ViewModels;

namespace PCL.Server.Desktop.Views;

public partial class CreateServerStep3View : UserControl
{
    public CreateServerStep3View()
    {
        InitializeComponent();
    }

    private void ApplyPreset(object? sender, Avalonia.Interactivity.RoutedEventArgs e)
    {
        if (sender is Button btn && btn.CommandParameter is string preset && DataContext is CreateServerWizardViewModel vm)
        {
            vm.ApplyPresetCommand.Execute(preset);
        }
    }
}