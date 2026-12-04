//go:build windows

package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/wgconf"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/winvpn"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/winroute"
)

func main() {
	configPath := flag.String("config", "", "path to WireGuard/AmneziaWG configuration file")
	checkOnly := flag.Bool("check", false, "run read-only Windows prerequisite diagnostics and exit")
	flag.Parse()
	if *checkOnly {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		report, err := winroute.DiagnoseWindows(ctx, "FreeTurn")
		if err != nil { fmt.Fprintf(os.Stderr, "diagnostics failed: %v\\n", err); os.Exit(1) }
		encoded, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(encoded))
		if !report.Administrator || !report.PowerShell || !report.NetTCPIP { os.Exit(1) }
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
		// A failed Start can still have a partially-applied network transaction.
		// Retry cleanup rather than exiting while routes may point at Wintun.
		for {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			cleanupErr := manager.Stop(cleanupCtx)
			cancel()
			if cleanupErr == nil { break }
			fmt.Fprintf(os.Stderr, "network rollback still pending; retrying: %v\n", cleanupErr)
			time.Sleep(3 * time.Second)
		}
		os.Exit(1)
	}
	fmt.Println("FreeTurn Windows tunnel is running. Press Ctrl+C to disconnect.")
	<-runCtx.Done()

	for {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := manager.Stop(cleanupCtx)
		cancel()
		if err == nil { break }
		fmt.Fprintf(os.Stderr, "disconnect cleanup incomplete; retrying: %v\n", err)
		time.Sleep(3 * time.Second)
	}
	fmt.Println("FreeTurn Windows tunnel stopped.")
}
