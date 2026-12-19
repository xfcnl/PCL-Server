Add-Type -AssemblyName System.Drawing
Add-Type -AssemblyName System.Windows.Forms

# Create a 64x64 bitmap
$bmp = New-Object System.Drawing.Bitmap(64, 64)
$graphics = [System.Drawing.Graphics]::FromImage($bmp)
$graphics.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias

# Background
$bgBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(0xFF, 0x10, 0x6A, 0xC4))
$rect = New-Object System.Drawing.Rectangle(0, 0, 64, 64)
$path = New-Object System.Drawing.Drawing2D.GraphicsPath
$path.AddArc($rect.X, $rect.Y, 16, 16, 180, 90)
$path.AddArc($rect.X + $rect.Width - 16, $rect.Y, 16, 16, 270, 90)
$path.AddArc($rect.X + $rect.Width - 16, $rect.Y + $rect.Height - 16, 16, 16, 0, 90)
$path.AddArc($rect.X, $rect.Y + $rect.Height - 16, 16, 16, 90, 90)
$path.CloseFigure()
$graphics.FillPath($bgBrush, $path)

# Draw "P" shape
$pen = New-Object System.Drawing.Pen([System.Drawing.Color]::White, 4)
$pen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
$pen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round

# Vertical bar
$graphics.DrawLine($pen, 16, 16, 16, 48)
# Top bar
$graphics.DrawLine($pen, 16, 16, 38, 16)
# Middle bar
$graphics.DrawLine($pen, 16, 28, 38, 28)

# Save as ICO
$bmp.Save("C:\Users\Admin\Documents\repo\PCL-Server\PCL.Server.Desktop\Assets\icon.ico", [System.Drawing.Imaging.ImageFormat]::Icon)

$graphics.Dispose()
$bmp.Dispose()

Write-Host "Icon created successfully"