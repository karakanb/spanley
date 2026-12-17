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
)

func Install() (string, error) {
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
		binPath, logDir = html.EscapeString(binPath), html.EscapeString(logDir)
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>dev.spanley.daemon</string>
    <key>ProgramArguments</key>
    <array>
        <string>%s</string>
        <string>daemon</string>
        <string>--log-file</string>
        <string>%s</string>
    </array>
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
`, binPath, filepath.Join(logDir, "daemon.log"), filepath.Join(logDir, "daemon.out.log"), filepath.Join(logDir, "daemon.err.log"))

		if err := os.WriteFile(plistPath, []byte(plist), 0o644); err != nil {
			return "", err
		}
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		_ = exec.Command("launchctl", "bootout", domain+"/dev.spanley.daemon").Run()
		if out, err := exec.Command("launchctl", "bootstrap", domain, plistPath).CombinedOutput(); err != nil {
			return plistPath, fmt.Errorf("wrote %s but launchctl bootstrap failed: %w (%s)", plistPath, err, string(out))
		}
		return plistPath, nil

	case "linux":
		unitDir := filepath.Join(home, ".config", "systemd", "user")
		if err := os.MkdirAll(unitDir, 0o755); err != nil {
			return "", err
		}
		unitPath := filepath.Join(unitDir, "spanley.service")
		quote := func(path string) string {
			return strconv.Quote(strings.NewReplacer("%", "%%", "$", "$$").Replace(path))
		}
		unit := fmt.Sprintf(`[Unit]
Description=Spanley Coding Agent Trace Collector Daemon
After=network-online.target

[Service]
ExecStart=%s daemon --log-file %s
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`, quote(binPath), quote(filepath.Join(logDir, "daemon.log")))
		if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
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
