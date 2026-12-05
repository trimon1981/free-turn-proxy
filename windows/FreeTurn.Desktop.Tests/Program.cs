using FreeTurn.Desktop;

var cases = new (string Input, string Secret)[]
{
    ("Authorization: Bearer abc123", "abc123"),
    ("Cookie: session=private-value", "private-value"),
    ("Set-Cookie: sid=private-cookie; Path=/", "private-cookie"),
    ("{\"private_key\":\"private-key-value\"}", "private-key-value"),
    ("{\"obf_key\":\"obfuscation-secret\"}", "obfuscation-secret"),
    ("api_key=api-secret", "api-secret"),
    ("client_secret: oauth-secret", "oauth-secret"),
    ("https://example.invalid/connect?access_token=url-secret&mode=1", "url-secret"),
    ("https://example.invalid/connect?refresh-token=refresh-secret", "refresh-secret"),
    ("https://example.invalid/connect?key=query-secret", "query-secret")
};

foreach (var (input, secret) in cases)
{
    var redacted = DiagnosticLog.RedactForDisplay(input);
    if (redacted.Contains(secret, StringComparison.Ordinal))
        throw new InvalidOperationException($"Sensitive value was not redacted: {input}");
    if (!redacted.Contains("[REDACTED]", StringComparison.Ordinal))
        throw new InvalidOperationException($"Redaction marker missing: {input}");
}

Console.WriteLine($"Passed {cases.Length} diagnostic redaction cases.");
