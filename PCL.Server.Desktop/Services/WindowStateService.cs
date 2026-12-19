using System;
using System.IO;
using System.Text.Json;

namespace PCL.Server.Desktop.Services;

public class WindowStateService : IWindowStateService
{
    private readonly string _statePath;

    public WindowStateService(string dataDirectory)
    {
        _statePath = Path.Combine(dataDirectory, "window-state.json");
    }

    public WindowStateData Load()
    {
        try
        {
            if (!File.Exists(_statePath))
                return new WindowStateData();

            var json = File.ReadAllText(_statePath);
            var state = JsonSerializer.Deserialize<WindowStateData>(json);
            return state ?? new WindowStateData();
        }
        catch
        {
            return new WindowStateData();
        }
    }

    public void Save(WindowStateData state)
    {
        try
        {
            var directory = Path.GetDirectoryName(_statePath);
            if (!string.IsNullOrEmpty(directory))
                Directory.CreateDirectory(directory);

            var json = JsonSerializer.Serialize(state, new JsonSerializerOptions { WriteIndented = true });
            File.WriteAllText(_statePath, json);
        }
        catch { }
    }
}