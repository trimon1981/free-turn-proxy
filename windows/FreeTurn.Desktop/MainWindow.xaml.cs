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
        Log("FreeTurn Windows desktop shell запущен с правами администратора.");
        Log("Выберите конфигурацию WireGuard / AmneziaWG для экспериментального Wintun-туннеля.");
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
                UseShellExecute = false,
                RedirectStandardInput = true,
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                CreateNoWindow = true,
                WorkingDirectory = AppContext.BaseDirectory
            };
            psi.ArgumentList.Add("-config");
            psi.ArgumentList.Add(_configPath);
            var process = new Process { StartInfo = psi, EnableRaisingEvents = true };
            process.OutputDataReceived += (_, args) =>
            {
                if (args.Data is null) return;
                Dispatcher.BeginInvoke(() =>
                {
                    Log(args.Data);
                    if (args.Data == "STATUS:CONNECTED")
                    {
                        StateText.Text = "Подключено";
                        StatusValue.Text = "Активно";
                    }
                    else if (args.Data == "STATUS:STOPPING")
                    {
                        StateText.Text = "Отключение…";
                        StatusValue.Text = "Отключение";
                    }
                    else if (args.Data == "STATUS:DISCONNECTED")
                    {
                        SetDisconnected();
                    }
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
            });

            if (!process.Start())
            {
                Log("Не удалось запустить туннель.");
                return;
            }
            _tunnel = process;
            process.BeginOutputReadLine();
            process.BeginErrorReadLine();
            StateText.Text = "Запускается…";
            StatusValue.Text = "Запуск";
            ConnectButton.IsEnabled = false;
            DisconnectButton.IsEnabled = true;
            Log("Туннель запущен. Ожидание подтверждения от ядра…");
        }
        catch (Exception ex) { Log($"Ошибка запуска: {ex.Message}"); SetDisconnected(); }
    }

    private async void Disconnect_Click(object sender, RoutedEventArgs e)
    {
        if (_tunnel is null || _tunnel.HasExited) { SetDisconnected(); return; }
        if (_stopping) return;
        _stopping = true;
        StateText.Text = "Отключение…";
        StatusValue.Text = "Отключение";
        DisconnectButton.IsEnabled = false;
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
            Log("Туннель ещё работает. Не завершайте приложение через диспетчер задач; сначала отключите VPN.");
        base.OnClosed(e);
    }
}
