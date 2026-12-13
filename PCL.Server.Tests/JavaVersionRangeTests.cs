using FluentAssertions;
using PCL.Server.Core.Java;
using Xunit;

namespace PCL.Server.Tests;

public class JavaVersionRangeTests
{
    [Fact]
    public void All_ReturnsTrueForAnyVersion()
    {
        var range = JavaVersionRange.All;
        range.Contains(new Version(8, 0)).Should().BeTrue();
        range.Contains(new Version(17, 0)).Should().BeTrue();
        range.Contains(new Version(21, 0, 1)).Should().BeTrue();
        range.Contains(new Version(999, 0)).Should().BeTrue();
    }

    [Fact]
    public void AtLeast_WorksCorrectly()
    {
        var range = JavaVersionRange.AtLeast(new Version(17, 0));
        range.Contains(new Version(16, 0)).Should().BeFalse();
        range.Contains(new Version(17, 0)).Should().BeTrue();
        range.Contains(new Version(17, 1)).Should().BeTrue();
        range.Contains(new Version(21, 0)).Should().BeTrue();
    }

    [Fact]
    public void AtMost_WorksCorrectly()
    {
        var range = JavaVersionRange.AtMost(new Version(8, 0));
        range.Contains(new Version(7, 0)).Should().BeTrue();
        range.Contains(new Version(8, 0)).Should().BeTrue();
        range.Contains(new Version(8, 1)).Should().BeFalse();
        range.Contains(new Version(11, 0)).Should().BeFalse();
    }

    [Fact]
    public void LessThan_WorksCorrectly()
    {
        var range = JavaVersionRange.LessThan(new Version(9, 0));
        range.Contains(new Version(8, 0)).Should().BeTrue();
        range.Contains(new Version(8, 0, 320)).Should().BeTrue();
        range.Contains(new Version(9, 0)).Should().BeFalse();
        range.Contains(new Version(11, 0)).Should().BeFalse();
    }

    [Fact]
    public void ClosedOpen_WorksCorrectly()
    {
        var range = JavaVersionRange.ClosedOpen(new Version(8, 0), new Version(11, 0));
        range.Contains(new Version(7, 0)).Should().BeFalse();
        range.Contains(new Version(8, 0)).Should().BeTrue();
        range.Contains(new Version(10, 0)).Should().BeTrue();
        range.Contains(new Version(11, 0)).Should().BeFalse();
    }

    [Fact]
    public void Intersect_CombinesRangesCorrectly()
    {
        var range1 = JavaVersionRange.AtLeast(new Version(8, 0));
        var range2 = JavaVersionRange.LessThan(new Version(11, 0));
        var intersected = range1.Intersect(range2);

        intersected.Contains(new Version(7, 0)).Should().BeFalse();
        intersected.Contains(new Version(8, 0)).Should().BeTrue();
        intersected.Contains(new Version(10, 0)).Should().BeTrue();
        intersected.Contains(new Version(11, 0)).Should().BeFalse();
    }

    [Fact]
    public void Intersect_EmptyRange_WhenNoOverlap()
    {
        var range1 = JavaVersionRange.AtLeast(new Version(17, 0));
        var range2 = JavaVersionRange.AtMost(new Version(8, 0));
        var intersected = range1.Intersect(range2);

        intersected.IsEmpty.Should().BeTrue();
    }

    [Theory]
    [InlineData("[8, 11)", true, false)]
    [InlineData("(8, 11]", false, true)]
    [InlineData("[8, 11]", true, true)]
    [InlineData("(8, 11)", false, false)]
    public void FromString_ParsesCorrectly(string str, bool minInc, bool maxInc)
    {
        var expectedMin = new Version(8, 0);
        var expectedMax = new Version(11, 0);
        var range = JavaVersionRange.FromString(str, s => new Version(int.Parse(s), 0));
        range.MinVersion.Should().Be(expectedMin);
        range.MinInclusive.Should().Be(minInc);
        range.MaxVersion.Should().Be(expectedMax);
        range.MaxInclusive.Should().Be(maxInc);
    }
}