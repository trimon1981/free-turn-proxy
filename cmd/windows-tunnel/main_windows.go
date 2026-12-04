//go:build windows

package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/samosvalishe/free-turn-proxy/internal/config"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/wgconf"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/winvpn"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/winroute"
	"github.com/samosvalishe/free-turn-proxy/mobile"
)

func main() {
	configPath := flag.String("config", "", "path to WireGuard/AmneziaWG configuration file")
	clientConfigPath := flag.String("validate-client-json", "", "validate a FreeTurn client JSON profile and exit")
	validateClientStdin := flag.Bool("validate-client-json-stdin", false, "validate a base64-encoded FreeTurn profile from stdin")
	runClientConfigPath := flag.String("client-json", "", "run a FreeTurn TURN profile through the native Windows Wintun lifecycle")
	clientConfigStdin := flag.Bool("client-json-stdin", false, "read a base64-encoded FreeTurn profile from stdin before accepting commands")
	checkOnly := flag.Bool("check", false, "run read-only Windows prerequisite diagnostics and exit")
	flag.Parse()
	if *clientConfigStdin {
		line, err := readStdinLine()
		if err != nil { fmt.Fprintf(os.Stderr, "read client config from stdin: %v\n", err); os.Exit(1) }
		const prefix = "client-json "
		if !strings.HasPrefix(strings.TrimSpace(line), prefix) { fmt.Fprintln(os.Stderr, "invalid stdin client config envelope"); os.Exit(1) }
		raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), prefix)))
		if err != nil { fmt.Fprintf(os.Stderr, "decode client config: %v\n", err); os.Exit(1) }
		runFreeTurnClientRaw(raw)
		return
	}
	if *runClientConfigPath != "" {
		raw, err := os.ReadFile(*runClientConfigPath)
		if err != nil { fmt.Fprintf(os.Stderr, "read FreeTurn profile: %v\n", err); os.Exit(1) }
		runFreeTurnClientRaw(raw)
		return
	}
	if *validateClientStdin {
		line, err := readStdinLine()
		if err != nil { fmt.Fprintf(os.Stderr, "read client config: %v\n", err); os.Exit(1) }
		const prefix = "client-json "
		encoded := strings.TrimPrefix(strings.TrimSpace(line), prefix)
		raw, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil { fmt.Fprintf(os.Stderr, "decode client config: %v\n", err); os.Exit(1) }
		validateClientConfig(raw)
		return
	}
	if *clientConfigPath != "" {
		raw, err := os.ReadFile(*clientConfigPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read client config: %v\n", err)
			os.Exit(1)
		}
		validateClientConfig(raw)
		return
	}
	if *checkOnly {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		report, err := winroute.DiagnoseWindows(ctx, "FreeTurn")
		if err != nil {
			fmt.Fprintf(os.Stderr, "diagnostics failed: %v\n", err)
			os.Exit(1)
		}
		encoded, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(encoded))
		if !report.Administrator || !report.PowerShell || !report.NetTCPIP {
			os.Exit(1)
		}
		return
	}
	if *configPath == "" {
		fmt.Fprintln(os.Stderr, "usage: free-turn-proxy-windows [-check] -config <path>")
		os.Exit(2)
	}
	raw, err := os.ReadFile(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read config: %v\n", err)
		os.Exit(1)
	}
	cfg, err := wgconf.Parse(string(raw))
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse tunnel config: %v\n", err)
		os.Exit(1)
	}

	manager := winvpn.New()
	runCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	if err := manager.Start(runCtx, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "start tunnel: %v\n", err)
		for {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			cleanupErr := manager.Stop(cleanupCtx)
			cancel()
			if cleanupErr == nil {
				break
			}
			fmt.Fprintf(os.Stderr, "network rollback still pending; retrying: %v\n", cleanupErr)
			time.Sleep(3 * time.Second)
		}
		os.Exit(1)
	}
	fmt.Println("STATUS:CONNECTED")
	fmt.Println("FreeTurn Windows tunnel is running. Send 'stop' or press Ctrl+C to disconnect.")

	// The desktop host runs elevated and controls this process through stdin.
	// EOF is not treated as a stop request so closing a GUI unexpectedly cannot
	// silently tear down a tunnel without running the normal cleanup path.
	stopCommand := make(chan struct{}, 1)
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			if strings.EqualFold(strings.TrimSpace(scanner.Text()), "stop") {
				select {
				case stopCommand <- struct{}{}:
				default:
				}
				return
			}
		}
	}()
	select {
	case <-runCtx.Done():
	case <-stopCommand:
		fmt.Println("STATUS:STOPPING")
	}

	for {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := manager.Stop(cleanupCtx)
		cancel()
		if err == nil {
			break
		}
		fmt.Fprintf(os.Stderr, "disconnect cleanup incomplete; retrying: %v\n", err)
		time.Sleep(3 * time.Second)
	}
	fmt.Println("STATUS:DISCONNECTED")
}


type desktopEventSink struct{}

func (desktopEventSink) OnState(state string, streams, total int, errMsg string) {
	fmt.Printf("STATE:%s STREAMS:%d TOTAL:%d", state, streams, total)
	if errMsg != "" { fmt.Printf(" ERROR:%s", errMsg) }
	fmt.Println()
}
func (desktopEventSink) OnLog(level, msg string, _ int64) {
	fmt.Printf("LOG:%s:%s\n", strings.ToUpper(level), msg)
}
func (desktopEventSink) OnVKAuthRequired() { fmt.Println("STATUS:VK_AUTH_REQUIRED") }
func (desktopEventSink) OnVKCookiesUpdated(string) {}

func validateClientConfig(raw []byte) {
	cfg, err := config.ParseClientJSON(raw, "")
	if err != nil { fmt.Fprintf(os.Stderr, "invalid client config: %v\n", err); os.Exit(1) }
	if cfg.ClientID == "" { fmt.Fprintln(os.Stderr, "invalid client config: clientId is required"); os.Exit(1) }
	fmt.Println("CLIENT_CONFIG_VALID")
}

func readStdinLine() (string, error) {
	var line strings.Builder
	var one [1]byte
	for {
		n, err := os.Stdin.Read(one[:])
		if n > 0 {
			if one[0] == '\n' { return line.String(), nil }
			if one[0] != '\r' { line.WriteByte(one[0]) }
		}
		if err != nil { return "", err }
	}
}

func runFreeTurnClientRaw(raw []byte) {
	stateDir, err := os.UserConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve user config directory: %v\n", err)
		os.Exit(1)
	}
	stateDir = stateDir + string(os.PathSeparator) + "FreeTurn"
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		fmt.Fprintf(os.Stderr, "create state directory: %v\n", err)
		os.Exit(1)
	}
	mobile.SetStateDir(stateDir)
	mobile.SetLogBuffer(true)
	mobile.SetEventSink(desktopEventSink{})
	fmt.Println("STATUS:STARTING")
	if err := mobile.StartTunnel(string(raw), -1); err != nil {
		mobile.SetEventSink(nil)
		fmt.Fprintf(os.Stderr, "start FreeTurn TURN tunnel: %v\n", err)
		os.Exit(1)
	}

	runCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	stopCommand := make(chan struct{}, 1)
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.EqualFold(line, "stop") {
				select { case stopCommand <- struct{}{}: default: }
				return
			}
			if strings.EqualFold(line, "reconnect") {
				mobile.Reconnect()
				fmt.Println("STATUS:RECONNECT_REQUESTED")
				continue
			}
			const prefix = "vk-session "
			if strings.HasPrefix(line, prefix) {
				payload, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(line, prefix)))
				if err != nil { fmt.Fprintln(os.Stderr, "VK session payload rejected"); continue }
				var input struct { Cookies string; UserAgent string }
				if err := json.Unmarshal(payload, &input); err != nil || strings.TrimSpace(input.Cookies) == "" { fmt.Fprintln(os.Stderr, "VK session payload rejected"); continue }
				if err := mobile.SetVKSession(input.Cookies, input.UserAgent); err != nil { fmt.Fprintln(os.Stderr, "VK session rejected: "+err.Error()); continue }
				fmt.Println("STATUS:VK_SESSION_ACCEPTED")
			}
		}
	}()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	healthTicker := time.NewTicker(15 * time.Second)
	defer healthTicker.Stop()
	lastHealth := ""
	for {
		select {
		case <-runCtx.Done():
			fmt.Println("STATUS:STOPPING")
			mobile.Stop()
			fmt.Println("STATUS:DISCONNECTED")
			mobile.SetEventSink(nil)
			return
		case <-stopCommand:
			fmt.Println("STATUS:STOPPING")
			mobile.Stop()
			fmt.Println("STATUS:DISCONNECTED")
			mobile.SetEventSink(nil)
			return
		case <-healthTicker.C:
			err := mobile.CheckTunnelNetworkHealth()
			status := "healthy"
			if err != nil { status = "drift" }
			if status != lastHealth {
				if err != nil { fmt.Printf("NETWORK:DRIFT ERROR:%s\\n", err) } else { fmt.Println("NETWORK:HEALTHY") }
				lastHealth = status
			}
		case <-ticker.C:
			state := mobile.GetState()
			if state.State == mobile.StateError {
				fmt.Fprintf(os.Stderr, "FreeTurn session failed: %s\n", state.ErrMsg)
				mobile.Stop()
				mobile.SetEventSink(nil)
				os.Exit(1)
			}
		}
	}
}
