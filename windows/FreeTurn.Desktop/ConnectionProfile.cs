namespace FreeTurn.Desktop;

public sealed class ConnectionProfile
{
    public string Id { get; set; } = Guid.NewGuid().ToString("N");
    public string Name { get; set; } = "FreeTurn profile";
    public string ConfigJson { get; set; } = "";
    public DateTime CreatedUtc { get; set; } = DateTime.UtcNow;
}
