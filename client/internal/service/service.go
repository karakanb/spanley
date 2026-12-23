package service

import (
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Options struct {
	// AutoUpdate lets the daemon replace its binary with newer signed releases.
	AutoUpdate bool
	// NoTelemetry turns off the daemon's anonymous liveness pings.
	NoTelemetry bool
}

// daemonArgs are the arguments after the binary path, shared by launchd and systemd.
func daemonArgs(logFile string, opts Options) []string {
	args := []string{"daemon", "--log-file", logFile}
	if !opts.AutoUpdate {
		args = append(args, "--no-auto-update")
	}
	if opts.NoTelemetry {
		args = append(args, "--no-telemetry")
	}
	return args
}

func Install(opts Options) (string, error) {
	binPath, err := os.Executable()
	if err != nil {
		return "", err
	}
	binPath, err = filepath.EvalSymlinks(binPath)
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	logDir := filepath.Join(home, ".local", "share", "spanley", "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return "", err
	}

	switch runtime.GOOS {
	case "darwin":
		plistDir := filepath.Join(home, "Library", "LaunchAgents")
		if err := os.MkdirAll(plistDir, 0o755); err != nil {
			return "", err
		}
		plistPath := filepath.Join(plistDir, "dev.spanley.daemon.plist")
		if err := os.WriteFile(plistPath, []byte(launchdPlist(binPath, logDir, opts)), 0o644); err != nil {
			return "", err
		}
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		_ = exec.Command("launchctl", "bootout", domain+"/dev.spanley.daemon").Run()
		// bootout returns before launchd has finished stopping the old daemon, and bootstrap fails
		// until it has, so retry for a few seconds.
		var lastErr error
		for attempt := 0; attempt < 20; attempt++ {
			if attempt > 0 {
				time.Sleep(500 * time.Millisecond)
			}
			out, err := exec.Command("launchctl", "bootstrap", domain, plistPath).CombinedOutput()
			if err == nil {
				return plistPath, nil
			}
			lastErr = fmt.Errorf("wrote %s but launchctl bootstrap failed: %w (%s)", plistPath, err, strings.TrimSpace(string(out)))
		}
		return plistPath, lastErr

	case "linux":
		unitDir := filepath.Join(home, ".config", "systemd", "user")
		if err := os.MkdirAll(unitDir, 0o755); err != nil {
			return "", err
		}
		unitPath := filepath.Join(unitDir, "spanley.service")
		if err := os.WriteFile(unitPath, []byte(systemdUnit(binPath, logDir, opts)), 0o644); err != nil {
			return "", err
		}
		for _, args := range [][]string{{"--user", "daemon-reload"}, {"--user", "enable", "spanley.service"}, {"--user", "restart", "spanley.service"}} {
			if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
				return unitPath, fmt.Errorf("systemctl %v: %w (%s)", args, err, out)
			}
		}
		return unitPath, nil

	default:
		return "", fmt.Errorf("automatic service installation is supported on macOS and Linux; run `spanley daemon` under your service manager on %s", runtime.GOOS)
	}
}

func launchdPlist(binPath, logDir string, opts Options) string {
	var args strings.Builder
	for _, a := range append([]string{binPath}, daemonArgs(filepath.Join(logDir, "daemon.log"), opts)...) {
		fmt.Fprintf(&args, "        <string>%s</string>\n", html.EscapeString(a))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>dev.spanley.daemon</string>
    <key>ProgramArguments</key>
    <array>
%s    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>%s</string>
    <key>StandardErrorPath</key>
    <string>%s</string>
</dict>
</plist>
`, args.String(), html.EscapeString(filepath.Join(logDir, "daemon.out.log")), html.EscapeString(filepath.Join(logDir, "daemon.err.log")))
}

func systemdQuote(s string) string {
	return strconv.Quote(strings.NewReplacer("%", "%%", "$", "$$").Replace(s))
}

func systemdUnit(binPath, logDir string, opts Options) string {
	cmd := []string{systemdQuote(binPath)}
	for _, a := range daemonArgs(filepath.Join(logDir, "daemon.log"), opts) {
		cmd = append(cmd, systemdQuote(a))
	}
	return fmt.Sprintf(`[Unit]
Description=Spanley Coding Agent Trace Collector Daemon
After=network-online.target

[Service]
ExecStart=%s
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`, strings.Join(cmd, " "))
}

// Restart restarts the installed background service if it runs binPath, so it picks up a new binary. It
// reports whether a service was restarted.
func Restart(binPath string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	switch runtime.GOOS {
	case "darwin":
		def, err := os.ReadFile(filepath.Join(home, "Library", "LaunchAgents", "dev.spanley.daemon.plist"))
		if err != nil || !strings.Contains(string(def), "<string>"+html.EscapeString(binPath)+"</string>") {
			return false
		}
		return exec.Command("launchctl", "kickstart", "-k", fmt.Sprintf("gui/%d/dev.spanley.daemon", os.Getuid())).Run() == nil
	case "linux":
		def, err := os.ReadFile(filepath.Join(home, ".config", "systemd", "user", "spanley.service"))
		if err != nil || !strings.Contains(string(def), "ExecStart="+systemdQuote(binPath)+" ") {
			return false
		}
		if exec.Command("systemctl", "--user", "is-active", "--quiet", "spanley.service").Run() != nil {
			return false
		}
		return exec.Command("systemctl", "--user", "restart", "spanley.service").Run() == nil
	}
	return false
}

func Uninstall() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		plistPath := filepath.Join(home, "Library", "LaunchAgents", "dev.spanley.daemon.plist")
		_ = exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d/dev.spanley.daemon", os.Getuid())).Run()
		return os.Remove(plistPath)
	case "linux":
		unitPath := filepath.Join(home, ".config", "systemd", "user", "spanley.service")
		_ = exec.Command("systemctl", "--user", "disable", "--now", "spanley.service").Run()
		return os.Remove(unitPath)
	default:
		return nil
	}
}
