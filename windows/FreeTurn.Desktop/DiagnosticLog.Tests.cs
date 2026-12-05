using Xunit;

namespace FreeTurn.Desktop.Tests;

public sealed class DiagnosticLogTests
{
    [Theory]
    [InlineData("Authorization: Bearer abc123", "[REDACTED]")]
    [InlineData("Cookie=vk_user=abc; privateKey=secret", "[REDACTED]")]
    [InlineData("{\"access_token\":\"abc123\",\"name\":\"demo\"}", "[REDACTED]")]
    [InlineData("https://example.test/?token=abc123&x=1", "token=[REDACTED]")]
    public void RedactForDisplayMasksSecrets(string input, string expected)
    {
        var actual = DiagnosticLog.RedactForDisplay(input);
        Assert.Contains(expected, actual);
        Assert.DoesNotContain("abc123", actual);
        Assert.DoesNotContain("secret", actual);
    }

    [Fact]
    public void RedactForDisplayKeepsNonSecretDiagnostics()
    {
        const string input = "NETWORK:HEALTHY interface=FreeTurn mtu=1280";
        Assert.Equal(input, DiagnosticLog.RedactForDisplay(input));
    }
}
