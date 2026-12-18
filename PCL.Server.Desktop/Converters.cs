using System;
using System.Globalization;
using Avalonia.Data.Converters;

namespace PCL.Server.Desktop;

public class BoolToBrushConverter : IValueConverter
{
    public object? Convert(object? value, Type targetType, object? parameter, CultureInfo culture)
    {
        if (value is not bool boolValue) return Avalonia.Media.Brushes.Transparent;
        if (parameter is not string paramStr) return boolValue ? Avalonia.Media.Brushes.Green : Avalonia.Media.Brushes.Gray;

        var parts = paramStr.Split(',');
        var trueBrush = parts.Length > 0 ? parts[0].Trim() : "Green";
        var falseBrush = parts.Length > 1 ? parts[1].Trim() : "Gray";

        return boolValue
            ? ParseBrush(trueBrush)
            : ParseBrush(falseBrush);
    }

    public object? ConvertBack(object? value, Type targetType, object? parameter, CultureInfo culture) => throw new NotSupportedException();

    private static Avalonia.Media.IBrush ParseBrush(string str)
    {
        if (str.StartsWith("{DynamicResource"))
        {
            var key = str.Replace("{DynamicResource ", "").Replace("}", "").Trim();
            return Avalonia.Application.Current?.TryGetResource(key, null, out var resource) == true && resource is Avalonia.Media.IBrush brush
                ? brush : Avalonia.Media.Brushes.Transparent;
        }
        return Avalonia.Media.Brush.Parse(str);
    }
}

public class BoolToYesNoConverter : IValueConverter
{
    public static readonly BoolToYesNoConverter Instance = new();
    public object? Convert(object? value, Type targetType, object? parameter, CultureInfo culture)
        => value is true ? "是" : "否";
    public object? ConvertBack(object? value, Type targetType, object? parameter, CultureInfo culture) => throw new NotSupportedException();
}

public class ObjectToBoolConverter : IValueConverter
{
    public static readonly ObjectToBoolConverter Instance = new();
    public object? Convert(object? value, Type targetType, object? parameter, CultureInfo culture)
        => value != null;
    public object? ConvertBack(object? value, Type targetType, object? parameter, CultureInfo culture) => throw new NotSupportedException();
}

public class StringToBoolConverter : IValueConverter
{
    public static readonly StringToBoolConverter Instance = new();
    public object? Convert(object? value, Type targetType, object? parameter, CultureInfo culture)
        => value is string s && !string.IsNullOrEmpty(s);
    public object? ConvertBack(object? value, Type targetType, object? parameter, CultureInfo culture) => throw new NotSupportedException();
}

public class InverseBoolConverter : IValueConverter
{
    public static readonly InverseBoolConverter Instance = new();
    public object? Convert(object? value, Type targetType, object? parameter, CultureInfo culture)
        => value is bool b ? !b : true;
    public object? ConvertBack(object? value, Type targetType, object? parameter, CultureInfo culture) => throw new NotSupportedException();
}

public class FoldAngleConverter : IValueConverter
{
    public static readonly FoldAngleConverter Instance = new();
    public object? Convert(object? value, Type targetType, object? parameter, CultureInfo culture)
        => value is true ? 90.0 : 0.0;
    public object? ConvertBack(object? value, Type targetType, object? parameter, CultureInfo culture) => throw new NotSupportedException();
}

public class StringConverters : IValueConverter
{
    public static readonly StringConverters IsNotNullOrEmpty = new();
    public object? Convert(object? value, Type targetType, object? parameter, CultureInfo culture)
        => value is string s && !string.IsNullOrEmpty(s);
    public object? ConvertBack(object? value, Type targetType, object? parameter, CultureInfo culture) => throw new NotSupportedException();
}

public class BoolToOpacityConverter : IValueConverter
{
    public static readonly BoolToOpacityConverter Instance = new();
    public object? Convert(object? value, Type targetType, object? parameter, CultureInfo culture)
        => value is true ? 1.0 : 0.4;
    public object? ConvertBack(object? value, Type targetType, object? parameter, CultureInfo culture) => throw new NotSupportedException();
}