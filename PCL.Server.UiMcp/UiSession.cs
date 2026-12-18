using System.Diagnostics;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using System.Text;
using FlaUI.Core;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Conditions;
using FlaUI.Core.Definitions;
using FlaUI.Core.Input;
using FlaUI.UIA3;

namespace PCL.Server.UiMcp;

/// <summary>持有桌面端进程与 UIA 会话，提供控件查找、操作与窗口截图。</summary>
public sealed class UiSession : IDisposable
{
    private UIA3Automation? _automation;
    private Application? _app;
    private AutomationElement? _window;

    [DllImport("user32.dll")] private static extern bool SetForegroundWindow(IntPtr hWnd);
    [DllImport("user32.dll")] private static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] private static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);

    public bool Connected => _window != null;

    public string Connect(string? exePath, string? dataDir, string? processName)
    {
        if (Connected) return "已连接。";
        _automation = new UIA3Automation();

        var name = string.IsNullOrWhiteSpace(processName) ? "PCL.Server.Desktop" : processName;
        var processes = Process.GetProcessesByName(name);
        if (processes.Length == 0)
        {
            if (string.IsNullOrWhiteSpace(exePath) || !File.Exists(exePath))
                return $"未找到运行中的 {name}。请提供有效 exe_path 以便启动，或先手动打开程序。";
            var psi = new ProcessStartInfo(exePath) { UseShellExecute = false };
            if (!string.IsNullOrWhiteSpace(dataDir)) psi.Environment["PCL_DESKTOP_DATA"] = dataDir;
            var started = Process.Start(psi) ?? throw new InvalidOperationException("启动失败");
            // 等待主窗口就绪
            for (var i = 0; i < 60 && started.MainWindowHandle == IntPtr.Zero; i++)
            {
                Thread.Sleep(500);
                started.Refresh();
            }
            processes = [started];
        }

        _app = Application.Attach(processes[0].Id);
        _window = _app.GetMainWindow(_automation, TimeSpan.FromSeconds(20));
        if (_window == null) return "进程存在，但未找到主窗口。";
        BringToFront();
        return $"已连接：{processes[0].ProcessName} (PID {processes[0].Id})，窗口「{SafeName(_window)}」。";
    }

    private AutomationElement Window => _window ?? throw new InvalidOperationException("未连接。请先调用 ui_connect。");

    private ConditionFactory Cf => new(new UIA3PropertyLibrary());

    public string Tree(int maxDepth)
    {
        var sb = new StringBuilder();
        var count = 0;
        void Walk(AutomationElement el, int depth)
        {
            if (depth > maxDepth || count > 350) return;
            count++;
            var name = SafeName(el);
            var type = el.ControlType;
            var rect = el.BoundingRectangle;
            var offscreen = el.Properties.IsOffscreen.ValueOrDefault;
            sb.AppendLine($"{new string(' ', depth * 2)}{type} | \"{name}\" | id={SafeId(el)} | {(el.IsEnabled ? "启用" : "禁用")}{(offscreen ? " | 离屏" : "")} | [{rect.X},{rect.Y} {rect.Width}x{rect.Height}]");
            foreach (var child in el.FindAllChildren()) Walk(child, depth + 1);
        }
        Walk(Window, 0);
        return count > 350 ? sb.AppendLine("…（节点过多已截断，可用 ui_find 精确查找）").ToString() : sb.ToString();
    }

    public List<AutomationElement> Find(string query, string? controlType)
    {
        var root = Window;
        IEnumerable<AutomationElement> all = root.FindAllDescendants();
        if (!string.IsNullOrWhiteSpace(controlType) &&
            Enum.TryParse<ControlType>(controlType, true, out var type))
            all = all.Where(e => e.ControlType == type);

        var exact = all.Where(e => Matches(e, query, exact: true)).ToList();
        return exact.Count > 0 ? exact : all.Where(e => Matches(e, query, exact: false)).ToList();
    }

    private static string SafeName(AutomationElement e)
    {
        try { return e.Name ?? ""; }
        catch { return ""; }
    }

    private static string SafeId(AutomationElement e)
    {
        try { return e.Properties.AutomationId.ValueOrDefault ?? ""; }
        catch { return ""; }
    }

    private static bool Matches(AutomationElement e, string query, bool exact)
    {
        if (query.StartsWith("auto:", StringComparison.OrdinalIgnoreCase))
            return string.Equals(SafeId(e), query[5..], StringComparison.OrdinalIgnoreCase);
        var name = SafeName(e);
        return exact ? string.Equals(name, query, StringComparison.OrdinalIgnoreCase)
            : name.Contains(query, StringComparison.OrdinalIgnoreCase);
    }

    public AutomationElement FindOne(string query, string? controlType)
    {
        var found = Find(query, controlType);
        if (found.Count == 0)
        {
            var candidates = Window.FindAllDescendants()
                .Where(e => !string.IsNullOrWhiteSpace(SafeName(e)) && !e.Properties.IsOffscreen.ValueOrDefault)
                .Select(e => $"{e.ControlType}:\"{SafeName(e)}\"").Distinct().Take(40);
            throw new InvalidOperationException($"找不到控件「{query}」。可见候选：\n{string.Join("\n", candidates)}");
        }
        return found[0];
    }

    public string Describe(AutomationElement e)
    {
        var sb = new StringBuilder();
        sb.AppendLine($"类型: {e.ControlType} | 名称: \"{SafeName(e)}\" | id={SafeId(e)}");
        sb.AppendLine($"启用: {e.IsEnabled} | 离屏: {e.Properties.IsOffscreen.ValueOrDefault} | 矩形: {e.BoundingRectangle}");
        if (e.Patterns.Value.IsSupported) sb.AppendLine($"值: {e.Patterns.Value.Pattern.Value}");
        if (e.Patterns.Toggle.IsSupported) sb.AppendLine($"勾选: {e.Patterns.Toggle.Pattern.ToggleState}");
        if (e.Patterns.ExpandCollapse.IsSupported) sb.AppendLine($"展开: {e.Patterns.ExpandCollapse.Pattern.ExpandCollapseState}");
        if (e.Patterns.SelectionItem.IsSupported) sb.AppendLine($"选中: {e.Patterns.SelectionItem.Pattern.IsSelected}");
        if (e.Patterns.Selection.IsSupported)
            sb.AppendLine($"选择项: {string.Join(", ", e.Patterns.Selection.Pattern.Selection.Value.Select(s => s.Name))}");
        sb.AppendLine($"支持: {(e.Patterns.Invoke.IsSupported ? "Invoke " : "")}{(e.Patterns.Value.IsSupported ? "Value " : "")}{(e.Patterns.Toggle.IsSupported ? "Toggle " : "")}{(e.Patterns.ExpandCollapse.IsSupported ? "ExpandCollapse " : "")}{(e.Patterns.SelectionItem.IsSupported ? "SelectionItem " : "")}{(e.Patterns.ScrollItem.IsSupported ? "ScrollItem " : "")}");
        return sb.ToString();
    }

    public string Click(string query, string? controlType)
    {
        var e = FindOne(query, controlType);
        if (e.Patterns.Invoke.IsSupported) { e.Patterns.Invoke.Pattern.Invoke(); return $"已 Invoke「{SafeName(e)}」。"; }
        if (e.Patterns.SelectionItem.IsSupported) { e.Patterns.SelectionItem.Pattern.Select(); return $"已 Select「{SafeName(e)}」。"; }
        if (e.Patterns.Toggle.IsSupported) { e.Patterns.Toggle.Pattern.Toggle(); return $"已 Toggle「{SafeName(e)}」。"; }
        try { e.Focus(); } catch { /* 自绘控件不支持焦点，直接鼠标点击 */ }
        BringToFront();
        var rect = e.BoundingRectangle;
        if (rect.IsEmpty) throw new InvalidOperationException($"「{SafeName(e)}」不可见，无法点击。");
        var cx = (int)(rect.X + rect.Width / 2);
        var cy = (int)(rect.Y + rect.Height / 2);
        Mouse.Click(new Point(cx, cy));
        return $"已鼠标点击「{SafeName(e)}」中心 ({cx},{cy})。";
    }

    public string SetText(string query, string text)
    {
        var e = FindOne(query, "Edit");
        if (e.Patterns.Value.IsSupported)
        {
            e.Patterns.Value.Pattern.SetValue(text);
            return $"已设置「{query}」= \"{text}\"";
        }
        e.Focus();
        Keyboard.TypeSimultaneously(FlaUI.Core.WindowsAPI.VirtualKeyShort.CONTROL, FlaUI.Core.WindowsAPI.VirtualKeyShort.KEY_A);
        Keyboard.Type(text);
        return $"已键盘输入到「{query}」。";
    }

    public string Key(string key)
    {
        var parsed = Enum.TryParse<FlaUI.Core.WindowsAPI.VirtualKeyShort>(key, true, out var vk)
            ? vk
            : throw new InvalidOperationException($"未知按键「{key}」，例如 ENTER / ESCAPE / TAB / F5 / UP / DOWN。");
        Keyboard.Press(parsed);
        return $"已按下 {vk}。";
    }

    public string Screenshot()
    {
        BringToFront();
        var window = Window;
        var rect = window.BoundingRectangle;
        if (rect.IsEmpty || rect.Width < 10) throw new InvalidOperationException("窗口不可见，无法截图。");
        var bmp = new Bitmap((int)rect.Width, (int)rect.Height);
        using (var g = Graphics.FromImage(bmp))
            g.CopyFromScreen((int)rect.X, (int)rect.Y, 0, 0, bmp.Size);
        var path = Path.Combine(Path.GetTempPath(), $"pcl-ui-{DateTime.Now:HHmmss-fff}.png");
        bmp.Save(path, ImageFormat.Png);
        bmp.Dispose();
        return path;
    }

    private void BringToFront()
    {
        var handle = (IntPtr)Window.Properties.NativeWindowHandle.Value;
        if (handle == IntPtr.Zero) return;
        ShowWindow(handle, 9); // SW_RESTORE
        SetForegroundWindow(handle);
        // 等待最小化还原，矩形从 -32000 恢复为真实坐标
        for (var i = 0; i < 20; i++)
        {
            Thread.Sleep(150);
            var rect = Window.BoundingRectangle;
            if (!rect.IsEmpty && rect.X > -30000 && rect.Width > 10) return;
        }
    }

    public void Dispose()
    {
        _window = null;
        _app = null;
        _automation?.Dispose();
        _automation = null;
    }
}
