using System.Text.RegularExpressions;

namespace PCL.Server.Core.Java;

/// <summary>
/// Java 版本范围
/// </summary>
public class JavaVersionRange
{
    public Version? MinVersion { get; set; }
    public bool MinInclusive { get; set; } = true;
    public Version? MaxVersion { get; set; }
    public bool MaxInclusive { get; set; } = false;

    public static JavaVersionRange All => new();

    public static JavaVersionRange AtLeast(Version min) => new() { MinVersion = min, MinInclusive = true };
    public static JavaVersionRange AtMost(Version max) => new() { MaxVersion = max, MaxInclusive = true };
    public static JavaVersionRange LessThan(Version max) => new() { MaxVersion = max, MaxInclusive = false };
    public static JavaVersionRange ClosedOpen(Version min, Version max) => new() { MinVersion = min, MinInclusive = true, MaxVersion = max, MaxInclusive = false };

    public JavaVersionRange Intersect(JavaVersionRange other)
    {
        var result = new JavaVersionRange();

        // Min
        if (MinVersion is not null && other.MinVersion is not null)
        {
            if (MinVersion > other.MinVersion || (MinVersion == other.MinVersion && !MinInclusive && other.MinInclusive))
            {
                result.MinVersion = MinVersion;
                result.MinInclusive = MinInclusive;
            }
            else
            {
                result.MinVersion = other.MinVersion;
                result.MinInclusive = other.MinInclusive;
            }
        }
        else if (MinVersion is not null)
        {
            result.MinVersion = MinVersion;
            result.MinInclusive = MinInclusive;
        }
        else if (other.MinVersion is not null)
        {
            result.MinVersion = other.MinVersion;
            result.MinInclusive = other.MinInclusive;
        }

        // Max
        if (MaxVersion is not null && other.MaxVersion is not null)
        {
            if (MaxVersion < other.MaxVersion || (MaxVersion == other.MaxVersion && !MaxInclusive && other.MaxInclusive))
            {
                result.MaxVersion = MaxVersion;
                result.MaxInclusive = MaxInclusive;
            }
            else
            {
                result.MaxVersion = other.MaxVersion;
                result.MaxInclusive = other.MaxInclusive;
            }
        }
        else if (MaxVersion is not null)
        {
            result.MaxVersion = MaxVersion;
            result.MaxInclusive = MaxInclusive;
        }
        else if (other.MaxVersion is not null)
        {
            result.MaxVersion = other.MaxVersion;
            result.MaxInclusive = other.MaxInclusive;
        }

        return result;
    }

    public bool Contains(Version version)
    {
        if (MinVersion is not null)
        {
            int cmp = version.CompareTo(MinVersion);
            if (cmp < 0 || (cmp == 0 && !MinInclusive)) return false;
        }
        if (MaxVersion is not null)
        {
            int cmp = version.CompareTo(MaxVersion);
            if (cmp > 0 || (cmp == 0 && !MaxInclusive)) return false;
        }
        return true;
    }

    public bool IsEmpty
    {
        get
        {
            if (MinVersion is not null && MaxVersion is not null)
            {
                int cmp = MinVersion.CompareTo(MaxVersion);
                if (cmp > 0) return true;
                if (cmp == 0 && (!MinInclusive || !MaxInclusive)) return true;
            }
            return false;
        }
    }

    public bool HasLower => MinVersion is not null;
    public bool HasUpper => MaxVersion is not null;
    public bool IsLowerInclusive => MinInclusive;
    public bool IsUpperInclusive => MaxInclusive;
    public Version? Lower => MinVersion;
    public Version? Upper => MaxVersion;

    public override string ToString()
    {
        var parts = new List<string>();
        if (MinVersion is not null)
            parts.Add($"{(MinInclusive ? "[" : "(")}{MinVersion}");
        else
            parts.Add("(-∞");

        if (MaxVersion is not null)
            parts.Add($"{MaxVersion}{(MaxInclusive ? "]" : ")")}");
        else
            parts.Add("+∞)");

        return string.Join(", ", parts);
    }

    public static JavaVersionRange FromString(string str, Func<string, Version> parseVersion)
    {
        // 简化解析：支持 [min, max], (min, max], [min, max), (min, max)
        str = str.Trim();
        if (str.StartsWith("(-∞") || str.StartsWith("(-infinity")) return All;

        bool minInc = str.StartsWith("[");
        bool maxInc = str.EndsWith("]");

        var content = str.Trim('[', '(', ']', ')', ' ');
        var parts = content.Split(',').Select(p => p.Trim()).ToArray();

        var range = new JavaVersionRange();
        if (parts.Length >= 1 && !string.IsNullOrEmpty(parts[0]) && parts[0] != "-∞" && parts[0] != "-infinity")
        {
            range.MinVersion = parseVersion(parts[0]);
            range.MinInclusive = minInc;
        }
        if (parts.Length >= 2 && !string.IsNullOrEmpty(parts[1]) && parts[1] != "+∞" && parts[1] != "+infinity")
        {
            range.MaxVersion = parseVersion(parts[1]);
            range.MaxInclusive = maxInc;
        }
        return range;
    }
}

/// <summary>
/// Java 安装信息
/// </summary>
public class JavaInstallation
{
    public string Path { get; set; } = "";          // java.exe 所在目录（bin 目录的父目录）
    public string ExecutablePath => System.IO.Path.Combine(Path, "bin", GetExecutableName());
    public Version? Version { get; set; }
    public string? Vendor { get; set; }
    public string? Architecture { get; set; }
    public bool IsValid { get; set; }
    public DateTime LastChecked { get; set; }
    public string? JavaHome => Path;
    public string Folder => Path;

    public string GetExecutableName() => OperatingSystem.IsWindows() ? "java.exe" : "java";

    public override string ToString() => $"{Vendor ?? "Unknown"} {Version} ({Architecture}) @ {Path}";

    public bool Equals(JavaInstallation? other)
    {
        if (other is null) return false;
        return string.Equals(Path, other.Path, StringComparison.OrdinalIgnoreCase);
    }

    public override int GetHashCode() => Path.GetHashCode(StringComparison.OrdinalIgnoreCase);
}

/// <summary>
/// Java 下载信息
/// </summary>
public class JavaDownloadInfo
{
    public string ComponentName { get; set; } = "";
    public JObject Manifest { get; set; } = new();
    public Version JavaVersion { get; set; } = new(0, 0);
    public string DownloadUrl { get; set; } = "";
    public long Size { get; set; }
    public string Sha256 { get; set; } = "";
}