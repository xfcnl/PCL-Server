$url = 'https://download.microsoft.com/download/8bdd4263-20c6-4e8b-93df-c599d1ee6900/8abaf360-f0ca-4fe5-b493-222f81155008/dotnet-sdk-8.0.428-win-x64.exe'
$output = "$env:TEMP\dotnet-sdk-8.0.428-win-x64.exe"
Write-Host "Downloading .NET SDK from $url..."
Invoke-WebRequest -Uri $url -OutFile $output
Write-Host "Installing .NET SDK..."
Start-Process -FilePath $output -ArgumentList '/install', '/quiet', '/norestart' -Wait
Write-Host "Installation complete."