using System.Text;
using System.Text.RegularExpressions;

namespace FreeTurn.Desktop;

public sealed class DiagnosticLog
{
    private const long MaxBytes = 2 * 1024 * 1024;
    private readonly object _gate = new();
    private readonly string _directory = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
        "FreeTurn", "logs");
    private readonly string _path;

    public DiagnosticLog()
    {
        Directory.CreateDirectory(_directory);
        _path = Path.Combine(_directory, "freeturn.log");
    }

    public string PathName => _path;

    public void Append(string line)
    {
        var safe = RedactForDisplay(line);
        var record = $"[{DateTimeOffset.Now:O}] {safe}{Environment.NewLine}";
        lock (_gate)
        {
            Directory.CreateDirectory(_directory);
            if (File.Exists(_path) && new FileInfo(_path).Length + Encoding.UTF8.GetByteCount(record) > MaxBytes)
            {
                var previous = _path + ".1";
                if (File.Exists(previous)) File.Delete(previous);
                File.Move(_path, previous);
            }
            File.AppendAllText(_path, record, new UTF8Encoding(false));
        }
    }

    public void Export(string destination)
    {
        lock (_gate)
        {
            using var output = new FileStream(destination, FileMode.Create, FileAccess.Write, FileShare.None);
            foreach (var source in new[] { _path + ".1", _path })
            {
                if (!File.Exists(source)) continue;
                using var input = new FileStream(source, FileMode.Open, FileAccess.Read, FileShare.ReadWrite);
                input.CopyTo(output);
            }
        }
    }

    public static string RedactForDisplay(string value)
    {
        value = Regex.Replace(value,
            @"(?i)(?:""(?:cookie|cookies|set-cookie|authorization|proxy-authorization|privatekey|private_key|obfkey|obf_key|password|access_token|access-token|refresh_token|refresh-token|api_key|api-key|client_secret|client-secret|secret)""\s*:\s*""?|(?:cookie|cookies|set-cookie|authorization|proxy-authorization|privatekey|private_key|obfkey|obf_key|password|access_token|access-token|refresh_token|refresh-token|api_key|api-key|client_secret|client-secret|secret)\s*[=:]\s*)[^""\r\n,;]+",
            "[REDACTED]");
        value = Regex.Replace(value,
            @"(?i)([?&](?:token|key|cookie|auth|password)=)[^&\s]+",
            "$1[REDACTED]");
        return value;
    }
}
