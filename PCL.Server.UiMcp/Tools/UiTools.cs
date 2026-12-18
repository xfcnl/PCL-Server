using System.ComponentModel;
using ModelContextProtocol.Server;

namespace PCL.Server.UiMcp.Tools;

[McpServerToolType]
public sealed class UiTools(UiSession session)
{
    private string Run(Func<string> action)
    {
        try { return action(); }
        catch (Exception ex) { return $"操作失败：{ex.Message}"; }
    }

    [McpServerTool(Name = "ui_connect"), Description("连接到 PCL Server 桌面窗口。已运行则附加，未运行则用 exe_path 启动。后续所有 UI 操作前必须先连接。")]
    public string Connect(
        [Description("桌面端 exe 完整路径（未运行时用于启动），可空")] string exePath = "",
        [Description("可选隔离数据目录 PCL_DESKTOP_DATA，仅启动新进程时生效")] string dataDir = "",
        [Description("进程名（不含 .exe），默认 PCL.Server.Desktop；连原版 PCL 可传 Plain Craft Launcher Community Edition")] string processName = "")
        => Run(() => session.Connect(exePath, dataDir, processName));

    [McpServerTool(Name = "ui_tree"), Description("输出窗口控件树：控件类型、名称、启用状态、位置尺寸。用于了解当前页面结构。")]
    public string Tree([Description("遍历深度，默认 5，最大 12")] int maxDepth = 5)
        => Run(() => session.Tree(Math.Clamp(maxDepth, 1, 12)));

    [McpServerTool(Name = "ui_find"), Description("按名称查找控件（支持模糊匹配；\"auto:xxx\" 按 AutomationId 精确查找），返回状态与支持的交互。")]
    public string Find(
        [Description("控件显示名称或 auto:AutomationId")] string name,
        [Description("可选控件类型过滤：Button / Edit / ComboBox / CheckBox / Text / ListItem / TabItem")] string controlType = "")
        => Run(() => string.Join("\n---\n", session.Find(name, controlType).Take(5).Select(session.Describe)));

    [McpServerTool(Name = "ui_click"), Description("点击控件：优先 Invoke（按钮），其次 Select（列表项）、Toggle（复选框），最后鼠标点击中心。")]
    public string Click(
        [Description("控件名称，支持模糊匹配")] string name,
        [Description("可选控件类型过滤，避免重名")] string controlType = "")
        => Run(() => session.Click(name, controlType));

    [McpServerTool(Name = "ui_set_text"), Description("向文本框写入内容（清空后覆盖）。如 服务器名称、安装目录、构建版本。")]
    public string SetText(
        [Description("文本框名称或 watermark 提示文字")] string name,
        [Description("要写入的文本")] string text)
        => Run(() => session.SetText(name, text));

    [McpServerTool(Name = "ui_state"), Description("读取单个控件详细状态：文本值、勾选、展开、选中、启用、位置。")]
    public string State([Description("控件名称")] string name, [Description("可选控件类型过滤")] string controlType = "")
        => Run(() => session.Describe(session.FindOne(name, controlType)));

    [McpServerTool(Name = "ui_key"), Description("发送按键到当前焦点：ENTER / ESCAPE / TAB / UP / DOWN / F5 等。ComboBox 展开后可用 UP/DOWN+ENTER 选择。")]
    public string Key([Description("按键名")] string key) => Run(() => session.Key(key));

    [McpServerTool(Name = "ui_screenshot"), Description("截取桌面窗口当前画面并保存 PNG，返回文件路径。用 read 工具查看图片，核对颜色、布局、动效结果。建议操作后等待动画结束再截图。")]
    public string Screenshot() => Run(session.Screenshot);

    [McpServerTool(Name = "ui_analyze"), Description("截取窗口并做像素分析：主色板占比、4x4 区域平均色。模型无法看图时用它核对配色（如主题蓝 #2B5FAA、卡片白、背景灰）。")]
    public string Analyze() => Run(() => UiAnalysis.Analyze(session.Screenshot()));

    [McpServerTool(Name = "ui_pixel"), Description("读取窗口截图中指定窗口相对坐标处的颜色（十六进制 RGB），用于核对具体控件颜色。")]
    public string Pixel([Description("窗口相对 X 坐标（像素）")] int x, [Description("窗口相对 Y 坐标（像素）")] int y)
        => Run(() => UiAnalysis.Pixel(session.Screenshot(), x, y));

    [McpServerTool(Name = "ui_diff"), Description("间隔拍摄两帧并比较变化像素比例，验证动效是否发生：页面切换、展开折叠、悬停高亮。操作前调用一次（含间隔），或在操作瞬间调用。")]
    public string Diff([Description("两帧间隔毫秒，默认 300，动画期间建议 150-400")] int intervalMs = 300)
        => Run(() =>
        {
            var first = session.Screenshot();
            Thread.Sleep(Math.Clamp(intervalMs, 50, 3000));
            var second = session.Screenshot();
            return UiAnalysis.Diff(first, second);
        });
}
