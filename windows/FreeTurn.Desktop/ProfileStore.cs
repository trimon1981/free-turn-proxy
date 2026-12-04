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
        return DecryptProfiles(File.ReadAllBytes(_path));
    }

    public void Save(IEnumerable<ConnectionProfile> profiles)
    {
        var directory = Path.GetDirectoryName(_path)!;
        Directory.CreateDirectory(directory);
        var encrypted = EncryptProfiles(profiles);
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

    public void ExportEncrypted(string destination)
    {
        var profiles = Load();
        WriteEncryptedFile(destination, profiles);
    }

    public void ImportEncrypted(string source, bool replace)
    {
        var imported = DecryptProfiles(File.ReadAllBytes(source));
        var merged = replace ? imported.ToList() : Load().ToList();
        if (!replace)
        {
            foreach (var profile in imported)
            {
                var existing = merged.FindIndex(x => x.Id == profile.Id);
                if (existing >= 0) merged[existing] = profile;
                else merged.Add(profile);
            }
        }
        Save(merged);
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

    private static byte[] EncryptProfiles(IEnumerable<ConnectionProfile> profiles)
    {
        var clear = JsonSerializer.SerializeToUtf8Bytes(profiles, new JsonSerializerOptions { WriteIndented = true });
        return ProtectedData.Protect(clear, Entropy, DataProtectionScope.CurrentUser);
    }

    private static List<ConnectionProfile> DecryptProfiles(byte[] encrypted)
    {
        try
        {
            var clear = ProtectedData.Unprotect(encrypted, Entropy, DataProtectionScope.CurrentUser);
            var profiles = JsonSerializer.Deserialize<List<ConnectionProfile>>(clear) ?? [];
            if (profiles.Any(x => string.IsNullOrWhiteSpace(x.Id) || string.IsNullOrWhiteSpace(x.ConfigJson)))
                throw new InvalidDataException("В резервной копии есть профиль без ID или конфигурации.");
            return profiles;
        }
        catch (CryptographicException ex)
        {
            throw new InvalidOperationException("Не удалось расшифровать резервную копию. Она создана другим пользователем Windows или повреждена.", ex);
        }
        catch (JsonException ex)
        {
            throw new InvalidOperationException("Файл профилей повреждён или имеет неизвестный формат.", ex);
        }
    }

    private static void WriteEncryptedFile(string destination, IEnumerable<ConnectionProfile> profiles)
    {
        var directory = Path.GetDirectoryName(Path.GetFullPath(destination))!;
        Directory.CreateDirectory(directory);
        var temp = destination + "." + Guid.NewGuid().ToString("N") + ".tmp";
        try
        {
            File.WriteAllBytes(temp, EncryptProfiles(profiles));
            File.Move(temp, destination, true);
        }
        finally
        {
            if (File.Exists(temp)) File.Delete(temp);
        }
    }
}
