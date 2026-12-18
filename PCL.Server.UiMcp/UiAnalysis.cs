using System.Drawing;
using System.Text;

namespace PCL.Server.UiMcp;

/// <summary>截图像素分析：主色板、网格平均色、控件中心颜色、双帧差异（动效检测）。</summary>
public static class UiAnalysis
{
    public static string Analyze(string pngPath)
    {
        using var bmp = new Bitmap(pngPath);
        var sb = new StringBuilder($"图像 {bmp.Width}x{bmp.Height}\n");

        // 主色板：RGB 各量化到 32 级，统计占比前 8
        var histogram = new Dictionary<int, int>();
        for (var y = 0; y < bmp.Height; y += 2)
        for (var x = 0; x < bmp.Width; x += 2)
        {
            var c = bmp.GetPixel(x, y);
            var key = (c.R / 32 << 10) | (c.G / 32 << 5) | (c.B / 32);
            histogram[key] = histogram.GetValueOrDefault(key) + 1;
        }
        var total = histogram.Values.Sum();
        sb.AppendLine("主色板（颜色 | 占比）:");
        foreach (var (key, count) in histogram.OrderByDescending(kv => kv.Value).Take(8))
        {
            var r = ((key >> 10) & 31) * 32 + 16;
            var g = ((key >> 5) & 31) * 32 + 16;
            var b = (key & 31) * 32 + 16;
            sb.AppendLine($"  #{r:X2}{g:X2}{b:X2} | {count * 100.0 / total:F1}%");
        }

        // 4x4 网格平均色，用于核对各区域配色
        sb.AppendLine("4x4 区域平均色（左上→右下）:");
        for (var row = 0; row < 4; row++)
        {
            var line = new List<string>();
            for (var col = 0; col < 4; col++)
                line.Add(Average(bmp, bmp.Width * col / 4, bmp.Height * row / 4, bmp.Width / 4, bmp.Height / 4));
            sb.AppendLine("  " + string.Join("  ", line));
        }
        return sb.ToString();
    }

    public static string Pixel(string pngPath, int x, int y)
    {
        using var bmp = new Bitmap(pngPath);
        if (x < 0 || y < 0 || x >= bmp.Width || y >= bmp.Height)
            return $"坐标超出图像范围（{bmp.Width}x{bmp.Height}）。";
        var c = bmp.GetPixel(x, y);
        return $"({x},{y}) = #{c.R:X2}{c.G:X2}{c.B:X2}（R={c.R} G={c.G} B={c.B}）";
    }

    public static string Diff(string firstPath, string secondPath)
    {
        using var a = new Bitmap(firstPath);
        using var b = new Bitmap(secondPath);
        if (a.Size != b.Size) return $"两帧尺寸不同（{a.Width}x{a.Height} vs {b.Width}x{b.Height}），可能发生了窗口尺寸变化。";
        long changed = 0, total = 0;
        for (var y = 0; y < a.Height; y += 2)
        for (var x = 0; x < a.Width; x += 2)
        {
            var ca = a.GetPixel(x, y);
            var cb = b.GetPixel(x, y);
            if (Math.Abs(ca.R - cb.R) + Math.Abs(ca.G - cb.G) + Math.Abs(ca.B - cb.B) > 24) changed++;
            total++;
        }
        var percent = changed * 100.0 / total;
        return $"变化像素占比 {percent:F2}%（{(percent < 0.5 ? "画面基本静止" : percent < 15 ? "局部变化，符合淡入淡出/悬停等动效" : "大面积变化，可能发生了页面切换或动画")}）。";
    }

    private static string Average(Bitmap bmp, int x0, int y0, int w, int h)
    {
        long r = 0, g = 0, b = 0, n = 0;
        for (var y = y0; y < y0 + h; y += 4)
        for (var x = x0; x < x0 + w; x += 4)
        {
            var c = bmp.GetPixel(x, y);
            r += c.R; g += c.G; b += c.B; n++;
        }
        return n == 0 ? "#??????" : $"#{r / n:X2}{g / n:X2}{b / n:X2}";
    }
}
