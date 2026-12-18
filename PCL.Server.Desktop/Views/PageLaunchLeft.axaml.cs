using Avalonia;
using Avalonia.Controls;
using Avalonia.Media.Imaging;

namespace PCL.Server.Desktop.Views;

public partial class PageLaunchLeft : UserControl
{
    public PageLaunchLeft() => InitializeComponent();

    public static readonly StyledProperty<ServerViewModel?> ServerProperty =
        AvaloniaProperty.Register<PageLaunchLeft, ServerViewModel?>(nameof(Server));

    public ServerViewModel? Server
    {
        get => GetValue(ServerProperty);
        set => SetValue(ServerProperty, value);
    }

    protected override void OnPropertyChanged(AvaloniaPropertyChangedEventArgs change)
    {
        base.OnPropertyChanged(change);
        if (change.Property != ServerProperty) return;
        var previous = ServerLogo.Source as Bitmap;
        ServerLogo.Source = null;
        previous?.Dispose();
        DefaultLogo.IsVisible = true;
        if (Server is not { } server) return;
        try
        {
            var path = Path.Combine(server.Directory, "server-icon.png");
            if (!File.Exists(path)) return;
            using var file = File.OpenRead(path);
            if (file.Length > 1024 * 1024) return;
            using var codec = SkiaSharp.SKCodec.Create(file);
            if (codec is null || codec.EncodedFormat != SkiaSharp.SKEncodedImageFormat.Png ||
                codec.Info.Width != codec.Info.Height || codec.Info.Width is < 1 or > 1024) return;
            using var image = SkiaSharp.SKBitmap.Decode(codec);
            if (image == null) return;
            using var png = image.Encode(SkiaSharp.SKEncodedImageFormat.Png, 100);
            if (png == null) return;
            using var stream = png.AsStream();
            ServerLogo.Source = new Bitmap(stream);
            DefaultLogo.IsVisible = false;
        }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException or ArgumentException or InvalidOperationException)
        {
            // 图标不可读时保留默认图标。
        }
    }
}
