using Avalonia.Controls;
using PCL.Server.Desktop.Services;
using PCL.Server.Desktop.ViewModels;

namespace PCL.Server.Desktop.Views;

public partial class CreateServerWizard : Window
{
    private readonly IDialogService _dialogService;

    public CreateServerWizard()
    {
        InitializeComponent();
        _dialogService = new DialogService(this);
    }

    public CreateServerWizard(ViewModels.CreateServerWizardViewModel viewModel) : this()
    {
        DataContext = viewModel;
        viewModel.PickDirectoryAsync = BrowseDirectoryAsync;
        viewModel.Completed += result => Close(result);
        Closed += (_, _) => viewModel.CancelLoading();
    }

    private async Task BrowseDirectoryAsync()
    {
        var path = await _dialogService.ShowFolderPickerAsync("选择服务器安装目录");
        if (path is not null && DataContext is ViewModels.CreateServerWizardViewModel vm)
        {
            vm.ServerDirectory = path;
        }
    }
}