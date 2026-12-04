using System.Text.Json;
using System.Text.Json.Nodes;

namespace FreeTurn.Desktop;

// Implements the v1 freeturn://<base64url(JSON)> share format used by the Go core.
public static class ShareLinkImporter
{
    public static ConnectionProfile Parse(string link)
    {
        const string scheme = "freeturn://";
        if (!link.StartsWith(scheme, StringComparison.Ordinal))
            throw new FormatException("Ожидается ссылка freeturn://.");
        var payload = link[scheme.Length..].Trim();
        if (payload.Length == 0) throw new FormatException("Пустая ссылка.");
        var base64 = payload.Replace('-', '+').Replace('_', '/');
        base64 += new string('=', (4 - base64.Length % 4) % 4);
        byte[] raw;
        try { raw = Convert.FromBase64String(base64); }
        catch (FormatException) { throw new FormatException("Некорректная Base64URL-ссылка."); }

        using var doc = JsonDocument.Parse(raw);
        var root = doc.RootElement;
        if (root.ValueKind != JsonValueKind.Object) throw new FormatException("Содержимое ссылки должно быть JSON-объектом.");
        if (!root.TryGetProperty("v", out var version)
            || version.ValueKind != JsonValueKind.Number
            || !version.TryGetInt32(out var versionNumber)
            || versionNumber != 1)
            throw new FormatException("Неподдерживаемая версия ссылки FreeTurn.");
        var provider = GetString(root, "provider");
        var peer = GetString(root, "peer");
        if (provider is not ("vk" or "direct")) throw new FormatException("Неизвестный provider в ссылке.");
        if (string.IsNullOrWhiteSpace(peer)) throw new FormatException("В ссылке отсутствует адрес peer.");
        var vkLink = GetString(root, "vk");
        if (provider == "vk" && string.IsNullOrWhiteSpace(vkLink))
            throw new FormatException("Для VK-профиля в ссылке отсутствует VK invite/join link.");

        var config = new JsonObject
        {
            ["peer"] = peer,
            ["clientId"] = GetString(root, "cid") is { Length: > 0 } cid ? cid : Guid.NewGuid().ToString("N"),
            ["provider"] = provider,
            ["routes"] = false,
            ["turn"] = new JsonObject
            {
                ["n"] = GetInt(root, "n", 12),
                ["transport"] = Default(GetString(root, "transport"), "tcp"),
                ["host"] = "",
                ["port"] = ""
            },
            ["proxy"] = new JsonObject
            {
                ["bond"] = GetBool(root, "bond"),
                ["mode"] = Default(GetString(root, "mode"), "udp"),
                ["listen"] = Default(GetString(root, "listen"), "127.0.0.1:9000")
            },
            ["vk"] = new JsonObject
            {
                ["links"] = provider == "vk" ? new JsonArray(JsonValue.Create(vkLink)) : new JsonArray(),
                ["streamsPerCred"] = GetInt(root, "spc", 12),
                ["platform"] = "desktop"
            },
            ["obf"] = new JsonObject
            {
                ["profile"] = Default(GetString(root, "obf"), "none"),
                ["key"] = GetString(root, "key"),
                ["timingMs"] = GetInt(root, "timing", 0)
            },
            ["dns"] = new JsonObject
            {
                ["mode"] = Default(GetString(root, "dns"), "auto"),
                ["servers"] = SplitCsv(GetString(root, "dnss"))
            },
            ["log"] = new JsonObject { ["debug"] = false }
        };

        if (root.TryGetProperty("kcp", out var kcp) && kcp.ValueKind == JsonValueKind.Object)
        {
            config["kcp"] = new JsonObject
            {
                ["noDelay"] = GetInt(kcp, "nodelay", 0),
                ["interval"] = GetInt(kcp, "interval", 0),
                ["resend"] = GetInt(kcp, "resend", 0),
                ["nc"] = GetInt(kcp, "nc", 0),
                ["sndWnd"] = GetInt(kcp, "sndwnd", 0),
                ["rcvWnd"] = GetInt(kcp, "rcvwnd", 0),
                ["mtu"] = GetInt(kcp, "mtu", 0),
                ["ackNoDelay"] = GetBool(kcp, "acknodelay")
            };
        }
        var wg = GetString(root, "wg");
        if (!string.IsNullOrWhiteSpace(wg))
        {
            config["tunnel"] = new JsonObject
            {
                ["mode"] = "awg",
                ["config"] = wg,
                ["mtu"] = 1280
            };
        }

        var name = GetString(root, "name");
        if (string.IsNullOrWhiteSpace(name)) name = peer;
        return new ConnectionProfile { Name = name, ConfigJson = config.ToJsonString(new JsonSerializerOptions { WriteIndented = true }) };
    }

    private static string GetString(JsonElement element, string name) =>
        element.TryGetProperty(name, out var value) && value.ValueKind == JsonValueKind.String ? value.GetString() ?? "" : "";

    private static int GetInt(JsonElement element, string name, int fallback) =>
        element.TryGetProperty(name, out var value) && value.TryGetInt32(out var result) ? result : fallback;

    private static bool GetBool(JsonElement element, string name) =>
        element.TryGetProperty(name, out var value) && value.ValueKind == JsonValueKind.True;

    private static string Default(string value, string fallback) => string.IsNullOrWhiteSpace(value) ? fallback : value;

    private static JsonArray SplitCsv(string value) =>
        new(value.Split(',', StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries)
            .Select(x => (JsonNode?)JsonValue.Create(x)).ToArray());
}
