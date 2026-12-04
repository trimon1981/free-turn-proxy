using Microsoft.Win32;
using System.Diagnostics;
using System.IO;
using System.Windows;

namespace FreeTurn.Desktop;

public partial class MainWindow : Window
{
    private string? _configPath;
    private Process? _tunnel;
    private bool _stopping;

    public MainWindow()
    {
        InitializeComponent();
        Log("FreeTurn Windows desktop shell запущен.");
        Log("Выберите wg-quick конфигурацию для экспериментального Wintun-туннеля.");
    }

    private string TunnelExe => Path.Combine(AppContext.BaseDirectory, "free-turn-proxy-windows-tunnel-amd64.exe");

    private void ChooseConfig_Click(object sender, RoutedEventArgs e)
    {
        var dialog = new OpenFileDialog
        {
            Title = "Выберите конфигурацию WireGuard / AmneziaWG",
            Filter = "VPN config (*.conf;*.txt)|*.conf;*.txt|Все файлы (*.*)|*.*",
            CheckFileExists = true
        };
        if (dialog.ShowDialog(this) != true) return;
        _configPath = dialog.FileName;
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
        if (_configPath is null || !File.Exists(_configPath))
        {
            Log("Сначала выберите файл конфигурации.");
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
                UseShellExecute = true,
                Verb = "runas",
                WorkingDirectory = AppContext.BaseDirectory
            };
            psi.ArgumentList.Add("-config");
            psi.ArgumentList.Add(_configPath);
            _tunnel = Process.Start(psi);
            if (_tunnel is null) { Log("Запуск туннеля отменён или не удался."); return; }
            _tunnel.EnableRaisingEvents = true;
            _tunnel.Exited += (_, _) => Dispatcher.Invoke(() =>
            {
                if (_stopping) return;
                SetDisconnected();
                Log($"Процесс туннеля завершился (код {_tunnel?.ExitCode}).");
            });
            StateText.Text = "Запускается…";
            StatusValue.Text = "Запуск";
            ConnectButton.IsEnabled = false;
            DisconnectButton.IsEnabled = true;
            Log("Запрошен запуск с правами администратора. Подключение считается активным только после подтверждения в журнале ядра.");
        }
        catch (System.ComponentModel.Win32Exception ex) when (ex.NativeErrorCode == 1223)
        {
            Log("Запрос прав администратора отменён.");
        }
        catch (Exception ex) { Log($"Ошибка запуска: {ex.Message}"); SetDisconnected(); }
    }

    private void Disconnect_Click(object sender, RoutedEventArgs e)
    {
        if (_tunnel is null || _tunnel.HasExited) { SetDisconnected(); return; }
        _stopping = true;
        try
        {
            // Ctrl+C is delivered to console processes via CloseMainWindow only if a console
            // window exists. Kill is deliberately avoided: the tunnel must run its rollback.
            _tunnel.CloseMainWindow();
            Log("Отправлен запрос на штатное закрытие. Не завершайте процесс принудительно.");
            _ = Task.Run(async () =>
            {
                try { await _tunnel.WaitForExitAsync().WaitAsync(TimeSpan.FromSeconds(30)); }
                catch { }
                Dispatcher.Invoke(() => { SetDisconnected(); _stopping = false; });
            });
        }
        catch (Exception ex) { Log($"Не удалось запросить отключение: {ex.Message}"); _stopping = false; }
    }

    private void SetDisconnected()
    {
        StateText.Text = "Отключено";
        StatusValue.Text = "Не подключено";
        ConnectButton.IsEnabled = true;
        DisconnectButton.IsEnabled = false;
    }

    private void Log(string message)
    {
        LogBox.AppendText($"[{DateTime.Now:HH:mm:ss}] {message}{Environment.NewLine}");
        LogBox.ScrollToEnd();
    }

    protected override void OnClosed(EventArgs e)
    {
        if (_tunnel is { HasExited: false })
            Log("Приложение закрывается при работающем туннеле. Отключите VPN штатно перед выходом.");
        base.OnClosed(e);
    }
}
