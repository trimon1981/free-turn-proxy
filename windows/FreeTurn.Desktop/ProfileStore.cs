using System.IO;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;

namespace FreeTurn.Desktop;

// The profile file is encrypted with Windows DPAPI for the current Windows user.
public sealed class ProfileStore
{
    private static readonly byte[] Entropy = Encoding.UTF8.GetBytes("FreeTurn.Desktop.Profiles.v1");
    private readonly string _path = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
        "FreeTurn", "profiles.dat");

    public IReadOnlyList<ConnectionProfile> Load()
    {
        if (!File.Exists(_path)) return [];
        try
        {
            var encrypted = File.ReadAllBytes(_path);
            var clear = ProtectedData.Unprotect(encrypted, Entropy, DataProtectionScope.CurrentUser);
            return JsonSerializer.Deserialize<List<ConnectionProfile>>(clear) ?? [];
        }
        catch (CryptographicException ex)
        {
            throw new InvalidOperationException("Не удалось расшифровать профили текущего пользователя Windows.", ex);
        }
        catch (JsonException ex)
        {
            throw new InvalidOperationException("Файл профилей повреждён или имеет неизвестный формат.", ex);
        }
    }

    public void Save(IEnumerable<ConnectionProfile> profiles)
    {
        var directory = Path.GetDirectoryName(_path)!;
        Directory.CreateDirectory(directory);
        var clear = JsonSerializer.SerializeToUtf8Bytes(profiles, new JsonSerializerOptions { WriteIndented = true });
        var encrypted = ProtectedData.Protect(clear, Entropy, DataProtectionScope.CurrentUser);
        var temp = _path + "." + Guid.NewGuid().ToString("N") + ".tmp";
        try
        {
            File.WriteAllBytes(temp, encrypted);
            File.Move(temp, _path, true);
        }
        finally
        {
            if (File.Exists(temp)) File.Delete(temp);
        }
    }

    public void Upsert(ConnectionProfile profile)
    {
        var profiles = Load().ToList();
        var index = profiles.FindIndex(x => x.Id == profile.Id);
        if (index >= 0) profiles[index] = profile;
        else profiles.Add(profile);
        Save(profiles);
    }

    public void Delete(string id) => Save(Load().Where(x => x.Id != id));
}
