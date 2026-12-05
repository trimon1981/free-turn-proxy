using Microsoft.Win32;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Text.Json;
using System.Windows;
using System.Windows.Controls;

namespace FreeTurn.Desktop;

public partial class MainWindow : Window
{
    private readonly ProfileStore _profileStore = new();
    private readonly DiagnosticLog _diagnosticLog = new();
    private List<ConnectionProfile> _profiles = [];
    private string? _configPath;
    private string? _clientConfigJson;
    private string? _temporaryConfigPath;
    private Process? _tunnel;
    private bool _stopping;

    public MainWindow()
    {
        InitializeComponent();
        Log("FreeTurn Windows desktop shell запущен с правами администратора.");
        Log($"Локальный журнал диагностики: {_diagnosticLog.PathName}");
        Log("Профили сохраняются в зашифрованном виде через Windows DPAPI (CurrentUser).");
        ReloadProfiles();
        UpdateConnectAvailability();
    }

    private string TunnelExe => Path.Combine(AppContext.BaseDirectory, "free-turn-proxy-windows-tunnel-amd64.exe");

    private void ReloadProfiles()
    {
        try
        {
            _profiles = _profileStore.Load().OrderBy(x => x.Name, StringComparer.CurrentCultureIgnoreCase).ToList();
            ProfilesList.ItemsSource = _profiles;
        }
        catch (Exception ex) { Log($"Не удалось загрузить профили: {ex.Message}"); }
    }

    private void ImportLink_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            var profile = ShareLinkImporter.Parse(ShareLinkBox.Text);
            ValidateImportedProfile(profile);
            _profileStore.Upsert(profile);
            ReloadProfiles();
            ProfilesList.SelectedItem = _profiles.FirstOrDefault(x => x.Id == profile.Id);
            Log($"Профиль «{profile.Name}» импортирован и сохранён в DPAPI-хранилище.");
            ShareLinkBox.Clear();
        }
        catch (Exception ex) { Log($"Ошибка импорта ссылки: {ex.Message}"); }
    }

    private void ValidateImportedProfile(ConnectionProfile profile)
    {
        if (!File.Exists(TunnelExe))
            throw new InvalidOperationException("Не найдено ядро FreeTurn Windows рядом с приложением. Переустановите полный комплект.");
        var psi = new ProcessStartInfo(TunnelExe)
        {
            UseShellExecute = false,
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            CreateNoWindow = true,
            WorkingDirectory = AppContext.BaseDirectory
        };
        psi.ArgumentList.Add("-validate-client-json-stdin");
        using var process = Process.Start(psi) ?? throw new InvalidOperationException("Не удалось запустить проверку конфигурации.");
        var encoded = Convert.ToBase64String(System.Text.Encoding.UTF8.GetBytes(profile.ConfigJson)).TrimEnd('=');
        process.StandardInput.WriteLine("client-json " + encoded);
        process.StandardInput.Close();
        var stdout = process.StandardOutput.ReadToEnd();
        var stderr = process.StandardError.ReadToEnd();
        process.WaitForExit();
        if (process.ExitCode != 0 || !stdout.Contains("CLIENT_CONFIG_VALID", StringComparison.Ordinal))
            throw new InvalidOperationException(string.IsNullOrWhiteSpace(stderr) ? "Ядро отклонило конфигурацию профиля." : stderr.Trim());
    }

    private void ProfilesList_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (ProfilesList.SelectedItem is ConnectionProfile profile)
        {
            if (_tunnel is { HasExited: false })
            {
                Log("Активный туннель не изменён. Отключитесь перед выбором другого профиля.");
                return;
            }

            // Selecting a saved FreeTurn profile must not leave a previously
            // selected standalone WG file armed behind the profile label.
            ActivateTurnProfile(profile);
            ProfileName.Text = profile.Name;
            ConfigValue.Text = "Профиль FreeTurn (TURN)";
            UpdateConnectAvailability();
        }
    }

    private void UseProfile_Click(object sender, RoutedEventArgs e)
    {
        if (ProfilesList.SelectedItem is not ConnectionProfile profile)
        {
            Log("Выберите профиль из списка.");
            return;
        }
        if (_tunnel is { HasExited: false })
        {
            Log("Сначала отключите активный туннель, затем меняйте профиль.");
            return;
        }
        try
        {
            ActivateTurnProfile(profile);
            ProfileName.Text = profile.Name;
            ConfigValue.Text = "Профиль FreeTurn (TURN)";
            Log($"Профиль «{profile.Name}» выбран для запуска через TURN.");
        }
        catch (Exception ex) { Log($"Не удалось подготовить профиль: {ex.Message}"); }
    }

    private void ExportBackup_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            var dialog = new SaveFileDialog
            {
                Title = "Сохранить зашифрованную резервную копию FreeTurn",
                Filter = "FreeTurn encrypted backup (*.ftbackup)|*.ftbackup",
                DefaultExt = ".ftbackup",
                FileName = "freeturn-profiles.ftbackup"
            };
            if (dialog.ShowDialog(this) != true) return;
            _profileStore.ExportEncrypted(dialog.FileName);
            Log($"Зашифрованная резервная копия сохранена: {dialog.FileName}");
            MessageBox.Show(this, "Резервная копия зашифрована DPAPI и доступна только этому пользователю Windows на этом компьютере/в соответствующем профиле Windows.", "FreeTurn", MessageBoxButton.OK, MessageBoxImage.Information);
        }
        catch (Exception ex) { Log($"Ошибка экспорта резервной копии: {ex.Message}"); }
    }

    private void ImportBackup_Click(object sender, RoutedEventArgs e)
    {
        var dialog = new OpenFileDialog
        {
            Title = "Выберите зашифрованную резервную копию FreeTurn",
            Filter = "FreeTurn encrypted backup (*.ftbackup)|*.ftbackup|Все файлы (*.*)|*.*",
            CheckFileExists = true
        };
        if (dialog.ShowDialog(this) != true) return;
        var choice = MessageBox.Show(this,
            "Да — заменить текущий список профилей. Нет — объединить резервную копию с текущими профилями.",
            "Восстановление FreeTurn", MessageBoxButton.YesNoCancel, MessageBoxImage.Warning);
        if (choice == MessageBoxResult.Cancel) return;
        try
        {
            _profileStore.ImportEncrypted(dialog.FileName, choice == MessageBoxResult.Yes);
            ReloadProfiles();
            Log($"Резервная копия восстановлена: {dialog.FileName}");
        }
        catch (Exception ex) { Log($"Ошибка восстановления резервной копии: {ex.Message}"); }
    }

    private void DeleteProfile_Click(object sender, RoutedEventArgs e)
    {
        if (ProfilesList.SelectedItem is not ConnectionProfile profile) return;
        if (MessageBox.Show(this, $"Удалить профиль «{profile.Name}»?", "FreeTurn", MessageBoxButton.YesNo, MessageBoxImage.Question) != MessageBoxResult.Yes)
            return;
        try
        {
            _profileStore.Delete(profile.Id);
            if (_temporaryConfigPath is not null) TryDeleteTemporaryConfig();
            _configPath = null;
            _clientConfigJson = null;
            ReloadProfiles();
            ProfileName.Text = "Конфигурация не выбрана";
            ConfigValue.Text = "Не выбрана";
            Log($"Профиль «{profile.Name}» удалён.");
        }
        catch (Exception ex) { Log($"Не удалось удалить профиль: {ex.Message}"); }
    }

    private void ChooseConfig_Click(object sender, RoutedEventArgs e)
    {
        var dialog = new OpenFileDialog
        {
            Title = "Выберите конфигурацию WireGuard / AmneziaWG",
            Filter = "VPN config (*.conf;*.txt)|*.conf;*.txt|Все файлы (*.*)|*.*",
            CheckFileExists = true
        };
        if (dialog.ShowDialog(this) != true) return;
        if (_tunnel is { HasExited: false })
        {
            Log("Сначала отключите активный туннель, затем выбирайте другую конфигурацию.");
            return;
        }
        TryDeleteTemporaryConfig();
        _clientConfigJson = null;
        _configPath = dialog.FileName;
        UpdateConnectAvailability();
        ProfileName.Text = Path.GetFileName(_configPath);
        ConfigValue.Text = Path.GetFileName(_configPath);
        Log($"Выбрана конфигурация: {_configPath}");
        Log("Файл содержит приватный ключ. Не отправляйте его в журнал или поддержку.");
    }

    private async void Check_Click(object sender, RoutedEventArgs e)
    {
        if (!File.Exists(TunnelExe))
        {
            Log("Не найден tunnel executable рядом с приложением.");
            return;
        }
        await RunDiagnosticAsync();
    }

    private async Task RunDiagnosticAsync()
    {
        try
        {
            var psi = new ProcessStartInfo(TunnelExe, "-check")
            {
                UseShellExecute = false,
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                CreateNoWindow = true,
                WorkingDirectory = AppContext.BaseDirectory
            };
            using var p = Process.Start(psi);
            if (p is null) { Log("Не удалось запустить диагностику."); return; }
            var stdout = await p.StandardOutput.ReadToEndAsync();
            var stderr = await p.StandardError.ReadToEndAsync();
            await p.WaitForExitAsync();
            Log("Диагностика Windows:");
            if (!string.IsNullOrWhiteSpace(stdout)) Log(stdout.Trim());
            if (!string.IsNullOrWhiteSpace(stderr)) Log(stderr.Trim());
            Log($"Код завершения диагностики: {p.ExitCode}");
        }
        catch (Exception ex) { Log($"Ошибка диагностики: {ex.Message}"); }
    }

    private void Connect_Click(object sender, RoutedEventArgs e)
    {
        if (_tunnel is { HasExited: false }) return;
        var clientProfile = _clientConfigJson is not null;
        var standaloneConfig = _configPath is not null && File.Exists(_configPath);
        if (!clientProfile && !standaloneConfig)
        {
            Log("Выберите сохранённый FreeTurn-профиль или локальный WG/AWG-файл.");
            return;
        }
        if (!File.Exists(TunnelExe))
        {
            Log("Не найден free-turn-proxy-windows-tunnel-amd64.exe рядом с приложением.");
            return;
        }

        try
        {
            var psi = new ProcessStartInfo(TunnelExe)
            {
                UseShellExecute = false,
                RedirectStandardInput = true,
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                CreateNoWindow = true,
                WorkingDirectory = AppContext.BaseDirectory
            };
            if (clientProfile) psi.ArgumentList.Add("-client-json-stdin");
            else { psi.ArgumentList.Add("-config"); psi.ArgumentList.Add(_configPath!); }
            var process = new Process { StartInfo = psi, EnableRaisingEvents = true };
            process.OutputDataReceived += (_, args) =>
            {
                if (args.Data is null) return;
                Dispatcher.BeginInvoke(() =>
                {
                    Log(args.Data);
                    if (args.Data == "STATUS:STARTING")
                    {
                        StateText.Text = "Устанавливается соединение…";
                        StatusValue.Text = "Подключение";
                    }
                    else if (args.Data.StartsWith("STATE:connected", StringComparison.Ordinal))
                    {
                        StateText.Text = "Подключено";
                        StatusValue.Text = "Активно";
                        ReconnectButton.IsEnabled = true;
                    }
                    else if (args.Data.StartsWith("STATE:auth_required", StringComparison.Ordinal))
                    {
                        StateText.Text = "Требуется вход VK";
                        StatusValue.Text = "Авторизация";
                    }
                    else if (args.Data.StartsWith("STATE:connecting", StringComparison.Ordinal))
                    {
                        StateText.Text = "Устанавливается соединение…";
                        StatusValue.Text = "Подключение";
                    }
                    else if (args.Data.StartsWith("STATE:error", StringComparison.Ordinal))
                    {
                        StateText.Text = "Ошибка подключения";
                        StatusValue.Text = "Ошибка";
                    }
                    else if (args.Data == "NETWORK:UPLINK_CHANGED")
                    {
                        StateText.Text = "Смена сети";
                        StatusValue.Text = "Переподключение";
                        Log("Обнаружена смена физического интерфейса. Обновлена привязка исходящих соединений; выполняется переподключение TURN.");
                    }
                    else if (args.Data == "NETWORK:HEALTHY")
                    {
                        if (StateText.Text == "Обнаружено изменение сети" || StateText.Text == "Смена сети")
                        {
                            StateText.Text = "Подключено";
                            StatusValue.Text = "Активно";
                        }
                        Log("Проверка сети: Wintun, MTU, DNS, адреса и маршруты соответствуют плану.");
                    }
                    else if (args.Data.StartsWith("NETWORK:DRIFT", StringComparison.Ordinal))
                    {
                        StateText.Text = "Обнаружено изменение сети";
                        StatusValue.Text = "Проверка сети";
                        Log("ПРЕДУПРЕЖДЕНИЕ: " + args.Data);
                    }
                    else if (args.Data == "STATUS:RECONNECT_REQUESTED")
                    {
                        StateText.Text = "Переподключение…";
                        StatusValue.Text = "Переподключение";
                        Log("Ядро получило запрос на пересоздание TURN-аллокаций.");
                    }
                    else if (args.Data == "STATUS:VK_AUTH_REQUIRED")
                    {
                        StateText.Text = "Требуется вход VK";
                        StatusValue.Text = "Авторизация";
                        VkSessionButton.IsEnabled = true;
                    }
                    else if (args.Data == "STATUS:VK_SESSION_ACCEPTED")
                    {
                        VkCookiesBox.Clear();
                        Log("Сессия VK принята ядром. Cookie не записаны в журнал.");
                    }
                    else if (args.Data == "STATUS:STOPPING")
                    {
                        StateText.Text = "Отключение…";
                        StatusValue.Text = "Отключение";
                    }
                    else if (args.Data == "STATUS:DISCONNECTED") SetDisconnected();
                });
            };
            process.ErrorDataReceived += (_, args) =>
            {
                if (args.Data is not null) Dispatcher.BeginInvoke(() => Log("ОШИБКА: " + args.Data));
            };
            process.Exited += (_, _) => Dispatcher.BeginInvoke(() =>
            {
                var exitCode = process.ExitCode;
                SetDisconnected();
                Log($"Процесс туннеля завершился (код {exitCode}).");
                _stopping = false;
                TryDeleteTemporaryConfig();
                VkSessionButton.IsEnabled = false;
                ReconnectButton.IsEnabled = false;
            });

            if (!process.Start())
            {
                Log("Не удалось запустить туннель.");
                return;
            }
            _tunnel = process;
            if (clientProfile)
            {
                var encoded = Convert.ToBase64String(System.Text.Encoding.UTF8.GetBytes(_clientConfigJson!)).TrimEnd('=');
                process.StandardInput.WriteLine("client-json " + encoded);
                process.StandardInput.Flush();
            }
            process.BeginOutputReadLine();
            process.BeginErrorReadLine();
            StateText.Text = "Запускается…";
            StatusValue.Text = "Запуск";
            ConnectButton.IsEnabled = false;
            DisconnectButton.IsEnabled = true;
            VkSessionButton.IsEnabled = clientProfile;
            Log("Туннель запущен. Ожидание подтверждения от ядра…");
        }
        catch (Exception ex) { Log($"Ошибка запуска: {ex.Message}"); SetDisconnected(); }
    }

    private async void VkSession_Click(object sender, RoutedEventArgs e)
    {
        if (_tunnel is null || _tunnel.HasExited)
        {
            Log("Сначала запустите FreeTurn-профиль.");
            return;
        }
        var cookies = VkCookiesBox.Password;
        if (string.IsNullOrWhiteSpace(cookies))
        {
            Log("Введите Cookie авторизованной сессии VK.");
            return;
        }
        try
        {
            var payload = JsonSerializer.Serialize(new { Cookies = cookies, UserAgent = VkUserAgentBox.Text });
            var encoded = Convert.ToBase64String(System.Text.Encoding.UTF8.GetBytes(payload)).TrimEnd('=');
            await _tunnel.StandardInput.WriteLineAsync("vk-session " + encoded);
            await _tunnel.StandardInput.FlushAsync();
            VkCookiesBox.Clear();
            Log("Данные сессии переданы процессу ядра через локальный stdin-канал; значение Cookie не журналируется.");
        }
        catch (Exception ex) { Log($"Не удалось передать сессию VK: {ex.Message}"); }
    }

    private async void Reconnect_Click(object sender, RoutedEventArgs e)
    {
        if (_tunnel is null || _tunnel.HasExited) return;
        try
        {
            await _tunnel.StandardInput.WriteLineAsync("reconnect");
            await _tunnel.StandardInput.FlushAsync();
            StateText.Text = "Переподключение…";
            StatusValue.Text = "Переподключение";
        }
        catch (Exception ex) { Log($"Не удалось запросить переподключение: {ex.Message}"); }
    }

    private async void Disconnect_Click(object sender, RoutedEventArgs e)
    {
        if (_tunnel is null || _tunnel.HasExited) { SetDisconnected(); return; }
        if (_stopping) return;
        _stopping = true;
        StateText.Text = "Отключение…";
        StatusValue.Text = "Отключение";
        DisconnectButton.IsEnabled = false;
        ReconnectButton.IsEnabled = false;
        try
        {
            await _tunnel.StandardInput.WriteLineAsync("stop");
            await _tunnel.StandardInput.FlushAsync();
            Log("Команда штатного отключения отправлена ядру. Ожидается очистка маршрутов и DNS.");
            await _tunnel.WaitForExitAsync().WaitAsync(TimeSpan.FromSeconds(90));
        }
        catch (TimeoutException)
        {
            Log("Отключение занимает больше 90 секунд. Ядро продолжает повторять очистку сети; процесс не будет завершён принудительно.");
            DisconnectButton.IsEnabled = true;
            _stopping = false;
        }
        catch (Exception ex)
        {
            Log($"Ошибка запроса отключения: {ex.Message}");
            DisconnectButton.IsEnabled = true;
            _stopping = false;
        }
    }

    private void ActivateTurnProfile(ConnectionProfile profile)
    {
        _clientConfigJson = profile.ConfigJson;
        _configPath = null;
        UpdateConnectAvailability();
    }

    private void TryDeleteTemporaryConfig()
    {
        if (_temporaryConfigPath is null) return;
        try { if (File.Exists(_temporaryConfigPath)) File.Delete(_temporaryConfigPath); }
        catch (Exception ex) { Log($"Не удалось удалить временный файл конфигурации: {ex.Message}"); }
        _temporaryConfigPath = null;
    }

    private void SetDisconnected()
    {
        StateText.Text = "Отключено";
        StatusValue.Text = "Не подключено";
        DisconnectButton.IsEnabled = false;
        ReconnectButton.IsEnabled = false;
        VkSessionButton.IsEnabled = false;
        UpdateConnectAvailability();
    }

    private void UpdateConnectAvailability()
    {
        var hasClientProfile = _clientConfigJson is not null;
        var hasStandaloneConfig = _configPath is not null && File.Exists(_configPath);
        ConnectButton.IsEnabled = (hasClientProfile || hasStandaloneConfig)
            && !(_tunnel is { HasExited: false });
    }

    private void Log(string message)
    {
        var safeMessage = DiagnosticLog.RedactForDisplay(message);
        LogBox.AppendText($"[{DateTime.Now:HH:mm:ss}] {safeMessage}{Environment.NewLine}");
        LogBox.ScrollToEnd();
        try { _diagnosticLog.Append(safeMessage); }
        catch (Exception ex) { LogBox.AppendText($"[{DateTime.Now:HH:mm:ss}] Не удалось записать файл журнала: {ex.Message}{Environment.NewLine}"); }
    }

    private void ExportLog_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            var dialog = new SaveFileDialog
            {
                Title = "Экспортировать журнал FreeTurn",
                Filter = "Text log (*.log)|*.log|Text file (*.txt)|*.txt",
                DefaultExt = ".log",
                FileName = $"freeturn-{DateTime.Now:yyyyMMdd-HHmmss}.log"
            };
            if (dialog.ShowDialog(this) != true) return;
            _diagnosticLog.Export(dialog.FileName);
            MessageBox.Show(this, "Журнал экспортирован. Cookie, токены и ключи маскируются при записи.",
                "FreeTurn", MessageBoxButton.OK, MessageBoxImage.Information);
        }
        catch (Exception ex) { Log($"Не удалось экспортировать журнал: {ex.Message}"); }
    }

    protected override void OnClosing(CancelEventArgs e)
    {
        if (_tunnel is { HasExited: false })
        {
            var choice = MessageBox.Show(this,
                "VPN-туннель ещё активен. Сначала отключите его штатно, чтобы восстановить маршруты и DNS. Закрыть приложение сейчас нельзя.",
                "FreeTurn — активное подключение", MessageBoxButton.OK, MessageBoxImage.Warning);
            e.Cancel = true;
            return;
        }
        base.OnClosing(e);
    }

    protected override void OnClosed(EventArgs e)
    {
        TryDeleteTemporaryConfig();
        base.OnClosed(e);
    }
}
