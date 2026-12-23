package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/collectors"
	"github.com/karakanb/spanley/client/internal/config"
	"github.com/karakanb/spanley/client/internal/daemon"
	"github.com/karakanb/spanley/client/internal/service"
	"github.com/karakanb/spanley/client/internal/telemetry"
	"github.com/karakanb/spanley/client/internal/update"
)

// Version is set at release build time; "dev" builds never self-update.
var Version = "dev"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	var err error
	switch sub {
	case "login":
		err = cmdLogin(args)
	case "enroll":
		err = cmdEnroll(args)
	case "daemon", "start":
		err = cmdDaemon(args)
	case "sync":
		err = cmdSync(args)
	case "status":
		err = cmdStatus(args)
	case "sources":
		err = cmdSources(args)
	case "install-service":
		err = cmdInstallService(args)
	case "uninstall-service":
		err = cmdUninstallService()
	case "update":
		err = cmdUpdate(args)
	case "version", "-v", "--version":
		fmt.Printf("spanley v%s (%s/%s)\n", Version, runtime.GOOS, runtime.GOARCH)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", sub)
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`spanley — Coding Agent Trace Collector Daemon & CLI

Usage:
  spanley login   --server <url> [--scopes ...]   Authenticate via single-command OAuth Device Flow
  spanley enroll  --server <url> --token-stdin    Enroll a managed workstation using an organization enrollment token via --token-stdin or SPANLEY_ENROLL_TOKEN
  spanley daemon  [--no-auto-update] [--no-telemetry]
                                                  Run background trace collection & remote-control daemon
  spanley sync    [--agents ...] [--dry-run]      Run an immediate incremental sync pass
  spanley status                                  Show device credentials, org, and cursor status
  spanley sources [--json]                        List discovered local coding agent trace sources
  spanley install-service [--no-auto-update] [--no-telemetry]
                                                  Install macOS launchd / Linux systemd background service
  spanley update  [--check]                       Install the latest signed release now
  spanley uninstall-service                       Remove installed background service
  spanley version                                 Print CLI version

Supported coding agents:
  claude_code, claude_cowork, antigravity, codex, opencode`)
}

func cmdLogin(args []string) error {
	fs := flag.NewFlagSet("login", flag.ExitOnError)
	serverURL := fs.String("server", envOrDefault("SPANLEY_SERVER", "http://localhost:8000"), "Spanley server URL")
	scopesFlag := fs.String("scopes", "ingest:write,config:read,command:exec", "Comma-separated scopes to request")
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config file path")
	noBrowser := fs.Bool("no-browser", false, "Do not attempt to open browser automatically")
	_ = fs.Parse(args)

	host, _ := os.Hostname()
	osUser := currentUsername()
	gitEmail := detectGitEmail()
	scopes := splitCSV(*scopesFlag)

	client := api.NewClient(*serverURL, "")
	ctx := context.Background()

	started, err := client.StartDeviceAuth(ctx, api.DeviceAuthStartRequest{
		Hostname:      host,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		OSUsername:    osUser,
		GitEmail:      gitEmail,
		DaemonVersion: Version,
		Scopes:        scopes,
	})
	if err != nil {
		return fmt.Errorf("failed to start device login: %w", err)
	}

	fmt.Println("\nAuthorize this device in your browser:")
	fmt.Printf("  URL:  %s\n", started.VerificationURIComplete)
	fmt.Printf("  Code: %s\n\n", started.UserCode)

	if !*noBrowser {
		openBrowser(started.VerificationURIComplete)
	}

	fmt.Println("Waiting for approval in browser...")
	interval := time.Duration(max(started.Interval, 2)) * time.Second
	deadline := time.Now().Add(time.Duration(started.ExpiresIn) * time.Second)

	for time.Now().Before(deadline) {
		time.Sleep(interval)
		poll, status, err := client.PollDeviceAuth(ctx, started.DeviceCode)
		if status == http.StatusConflict || status == http.StatusNotFound {
			return errors.New("device authorization no longer available; run spanley login again")
		}
		if err != nil {
			if status == http.StatusOK {
				return err
			}
			continue
		}
		if status == http.StatusOK && poll.Status == "approved" {
			cfg := &config.Config{
				ServerURL:     strings.TrimRight(*serverURL, "/"),
				DeviceToken:   poll.DeviceToken,
				DeviceID:      poll.DeviceID,
				DeviceName:    poll.DeviceName,
				OrgID:         poll.Organization.ID,
				OrgName:       poll.Organization.Name,
				OrgSlug:       poll.Organization.Slug,
				Scopes:        poll.Scopes,
				WatchedAgents: poll.WatchedAgents,
				RemoteConfig:  poll.RemoteConfig,
			}
			if err := config.Save(*cfgPath, cfg); err != nil {
				return err
			}
			fmt.Printf("✓ Authenticated! Device #%d linked to %s (%s)\n", cfg.DeviceID, cfg.OrgName, cfg.OrgSlug)
			fmt.Printf("  Saved scoped credentials to %s (mode 0600)\n", *cfgPath)
			fmt.Println("  Next: run `spanley sync` to test or `spanley install-service` to run continuously.")
			return nil
		}
		if status == http.StatusForbidden || poll.Status == "denied" {
			return fmt.Errorf("authorization request was denied")
		}
		if status == http.StatusGone || poll.Status == "expired" {
			return fmt.Errorf("authorization code expired")
		}
	}

	return fmt.Errorf("timed out waiting for device authorization")
}

func cmdEnroll(args []string) error {
	fs := flag.NewFlagSet("enroll", flag.ExitOnError)
	serverURL := fs.String("server", envOrDefault("SPANLEY_SERVER", "http://localhost:8000"), "Spanley server URL")
	stdin := fs.Bool("token-stdin", false, "Read the enrollment token from standard input")
	token := fs.String("token", "", "Organization enrollment token (spanley_enr_...)")
	name := fs.String("name", "", "Display name for this device (defaults to hostname)")
	gitEmailFlag := fs.String("email", "", "Employee email override (defaults to git config user.email)")
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config file path")
	_ = fs.Parse(args)

	if *stdin {
		if *token != "" {
			return errors.New("choose one enrollment token source")
		}
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() {
			return errors.New("could not read enrollment token")
		}
		*token = scanner.Text()
	} else if *token == "" {
		*token = os.Getenv("SPANLEY_ENROLL_TOKEN")
	}
	if strings.TrimSpace(*token) == "" {
		return fmt.Errorf("--token (or SPANLEY_ENROLL_TOKEN) is required")
	}

	host, _ := os.Hostname()
	devName := strings.TrimSpace(*name)
	if devName == "" {
		devName = host
	}
	email := strings.TrimSpace(*gitEmailFlag)
	if email == "" {
		email = detectGitEmail()
	}

	client := api.NewClient(*serverURL, "")
	resp, err := client.Enroll(context.Background(), api.EnrollRequest{
		EnrollmentToken: strings.TrimSpace(*token),
		Name:            devName,
		Hostname:        host,
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		OSUsername:      currentUsername(),
		GitEmail:        email,
		DaemonVersion:   Version,
	})
	if err != nil {
		return fmt.Errorf("enrollment failed: %w", err)
	}

	cfg := &config.Config{
		ServerURL:     strings.TrimRight(*serverURL, "/"),
		DeviceToken:   resp.DeviceToken,
		DeviceID:      resp.DeviceID,
		DeviceName:    resp.DeviceName,
		OrgID:         resp.Organization.ID,
		OrgName:       resp.Organization.Name,
		OrgSlug:       resp.Organization.Slug,
		Scopes:        resp.Scopes,
		WatchedAgents: resp.WatchedAgents,
		RemoteConfig:  resp.RemoteConfig,
	}
	if err := config.Save(*cfgPath, cfg); err != nil {
		return err
	}

	fmt.Printf("✓ Enrolled %s (device #%d) into %s (%s)\n", cfg.DeviceName, cfg.DeviceID, cfg.OrgName, cfg.OrgSlug)
	fmt.Printf("  Scopes: %s\n", strings.Join(cfg.Scopes, ", "))
	fmt.Printf("  Config saved to %s\n", *cfgPath)
	return nil
}

func cmdDaemon(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config file path")
	statePath := fs.String("state", config.DefaultStatePath(), "State file path")
	logFile := fs.String("log-file", "", "Write logs to this file, rotated at 10 MB (default: stdout)")
	noAutoUpdate := fs.Bool("no-auto-update", false, "Do not install newer signed releases automatically")
	noTelemetry := fs.Bool("no-telemetry", false, "Do not send anonymous liveness pings")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return fmt.Errorf("not enrolled yet (%w). Run `spanley login` or `spanley enroll` first", err)
	}
	st, err := loadState(*statePath)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	runner := daemon.New(Version, *cfgPath, *statePath, cfg, st)
	var logW *daemon.RotatingLog
	if *logFile != "" {
		if logW, err = daemon.NewRotatingLog(*logFile, 10<<20, 3); err != nil {
			return err
		}
		runner.Logger.SetOutput(logW)
	}
	if !*noAutoUpdate {
		if runner.Updater, err = newUpdater(); err != nil {
			runner.Logger.Printf("automatic updates disabled: %v", err)
		}
	}
	if !*noTelemetry {
		if runner.Telemetry, err = telemetry.New(filepath.Dir(*statePath)); err != nil {
			runner.Logger.Printf("telemetry disabled: %v", err)
		}
	}
	err = runner.Run(ctx)
	if logW != nil {
		logW.Close()
	}
	if errors.Is(err, daemon.ErrRestart) {
		stop()
		return update.Restart(runner.Updater.Executable)
	}
	return err
}

func newUpdater() (*update.Updater, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return update.New(Version, filepath.Join(home, ".local", "share", "spanley", "sigstore"))
}

func cmdUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "Only report whether a newer release is available")
	_ = fs.Parse(args)

	u, err := newUpdater()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	latest, err := u.Latest(ctx)
	if err != nil {
		return err
	}
	if !update.Newer(latest, Version) {
		fmt.Printf("✓ spanley v%s is up to date (latest release: v%s)\n", Version, latest)
		return nil
	}
	if *check {
		fmt.Printf("v%s is available (running v%s). Run `spanley update` to install it.\n", latest, Version)
		return nil
	}
	if err := u.Apply(ctx, latest); err != nil {
		return err
	}
	fmt.Printf("✓ Updated %s to v%s\n", u.Executable, latest)
	if service.Restart(u.Executable) {
		fmt.Println("  Restarted the background service.")
	}
	return nil
}

// loadState loads the cursor state; a corrupt file is moved aside with a warning and syncing starts over
// (safe, since the server dedupes events).
func loadState(path string) (*config.State, error) {
	st, err := config.LoadState(path)
	if errors.Is(err, config.ErrCorruptState) {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		return st, nil
	}
	return st, err
}

func cmdSync(args []string) error {
	fs := flag.NewFlagSet("sync", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config file path")
	statePath := fs.String("state", config.DefaultStatePath(), "State file path")
	agentsFlag := fs.String("agents", "", "Comma-separated subset of configured agents to sync")
	maxFiles := fs.Int("max-files", 0, "Optional limit on trace files per agent (0 = unlimited, server rate-limited)")
	maxEvents := fs.Int("max-events", 0, "Optional limit on events per file (0 = unlimited, server rate-limited)")
	dryRun := fs.Bool("dry-run", false, "Discover and parse locally without uploading or updating cursors")
	_ = fs.Parse(args)

	if *maxEvents < 0 || *maxFiles < 0 {
		return errors.New("sync limits must be non-negative")
	}
	read := loadState
	if *dryRun {
		read = config.InspectState
	}
	st, err := read(*statePath)
	if err != nil {
		return err
	}
	opts := collectors.Options{
		MaxFiles:      *maxFiles,
		MaxEventsFile: *maxEvents,
		RedactSecrets: true,
		DryRun:        *dryRun,
	}

	if *dryRun {
		agents := splitCSV(*agentsFlag)
		if len(agents) == 0 {
			agents = config.DefaultWatchedAgents()
		}
		cfg := &config.Config{WatchedAgents: agents}
		runner := daemon.New(Version, *cfgPath, *statePath, cfg, st)
		if _, err := runner.SyncOnce(context.Background(), opts); err != nil {
			return err
		}
		fmt.Println("Dry run complete: nothing was uploaded and no cursors moved.")
		return nil
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return fmt.Errorf("not enrolled yet (%w). Run `spanley login` or `spanley enroll` first", err)
	}
	if cfg.CommandPaused || cfg.RemoteConfig.Paused {
		return api.ErrPaused
	}
	if *agentsFlag != "" {
		selected := splitCSV(*agentsFlag)
		if len(selected) == 0 {
			return errors.New("specify at least one watched agent")
		}
		for _, agent := range selected {
			if !slices.Contains(cfg.WatchedAgents, agent) {
				return fmt.Errorf("agent %q is not enabled for this device", agent)
			}
		}
		cfg.WatchedAgents = selected
	}
	opts.RedactSecrets = cfg.RemoteConfig.RedactSecrets

	runner := daemon.New(Version, *cfgPath, *statePath, cfg, st)
	res, err := runner.SyncOnce(context.Background(), opts)
	if err != nil {
		return err
	}
	if res.SessionsUpserted == 0 {
		fmt.Println("✓ No new events to sync.")
		return nil
	}
	fmt.Printf("✓ Synced %d sessions (%d new events, %d updated, %d unchanged, %d bytes, driver=%s)\n",
		res.SessionsUpserted, res.EventsInserted, res.EventsUpdated, res.EventsSkipped, res.BytesStored, res.StorageDriver)
	return nil
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config file path")
	statePath := fs.String("state", config.DefaultStatePath(), "State file path")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Printf("Status:       Not enrolled (config missing at %s)\n", *cfgPath)
		fmt.Println("Run `spanley login --server <url>` or `spanley enroll --server <url> --token <token>`")
		return nil
	}
	st, err := config.InspectState(*statePath)
	if err != nil {
		return err
	}

	fmt.Printf("Spanley CLI:   v%s (%s/%s)\n", Version, runtime.GOOS, runtime.GOARCH)
	fmt.Printf("Server:       %s\n", cfg.ServerURL)
	fmt.Printf("Organization: %s (%s)\n", cfg.OrgName, cfg.OrgSlug)
	fmt.Printf("Device:       #%d (%s)\n", cfg.DeviceID, cfg.DeviceName)
	fmt.Printf("Scopes:       %s\n", strings.Join(cfg.Scopes, ", "))
	fmt.Printf("Agents:       %s\n", strings.Join(cfg.WatchedAgents, ", "))
	fmt.Printf("Sync Every:   %ds (redact=%v, paused=%v)\n",
		cfg.RemoteConfig.SyncIntervalSeconds, cfg.RemoteConfig.RedactSecrets, cfg.RemoteConfig.Paused)
	if st != nil {
		fmt.Printf("Cursors:      %d tracked trace sources (%s)\n", st.Count(), *statePath)
	}

	client := api.NewClient(cfg.ServerURL, cfg.DeviceToken)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Health(ctx); err != nil {
		fmt.Printf("Connection:   UNREACHABLE (%v)\n", err)
	} else {
		fmt.Println("Connection:   HEALTHY")
	}
	return nil
}

func cmdSources(args []string) error {
	fs := flag.NewFlagSet("sources", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "Output as JSON")
	_ = fs.Parse(args)

	discovered := collectors.DiscoverAll(nil, collectors.Options{})
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(discovered)
	}

	total := 0
	for _, agent := range config.DefaultWatchedAgents() {
		list := discovered[agent]
		total += len(list)
		fmt.Printf("%-15s %4d trace source(s)\n", agent, len(list))
		for i, s := range list {
			if i >= 3 {
				fmt.Printf("                  ... +%d more\n", len(list)-3)
				break
			}
			fmt.Printf("                  • %s (%d bytes)\n", s.Path, s.SizeBytes)
		}
	}
	fmt.Printf("\nTotal discovered sources: %d\n", total)
	return nil
}

func cmdInstallService(args []string) error {
	fs := flag.NewFlagSet("install-service", flag.ExitOnError)
	noAutoUpdate := fs.Bool("no-auto-update", false, "Keep this version instead of installing newer signed releases automatically")
	noTelemetry := fs.Bool("no-telemetry", false, "Do not send anonymous liveness pings")
	_ = fs.Parse(args)

	path, err := service.Install(service.Options{AutoUpdate: !*noAutoUpdate, NoTelemetry: *noTelemetry})
	if err != nil {
		return err
	}
	fmt.Printf("✓ Installed and started Spanley background service at %s\n", path)
	if *noAutoUpdate {
		fmt.Println("  Automatic updates are off; run `spanley update` to upgrade.")
	} else {
		fmt.Println("  Automatic updates are on; pass --no-auto-update to turn them off.")
	}
	return nil
}

func cmdUninstallService() error {
	if err := service.Uninstall(); err != nil {
		return err
	}
	fmt.Println("✓ Uninstalled Spanley background service")
	return nil
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func currentUsername() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

func detectGitEmail() string {
	out, err := exec.Command("git", "config", "--global", "user.email").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func openBrowser(rawURL string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", rawURL).Start()
	case "linux":
		_ = exec.Command("xdg-open", rawURL).Start()
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	}
}
