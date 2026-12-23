package daemon

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/collectors"
	"github.com/karakanb/spanley/client/internal/config"
	"github.com/karakanb/spanley/client/internal/redact"
	"github.com/karakanb/spanley/client/internal/telemetry"
	"github.com/karakanb/spanley/client/internal/update"
)

type Runner struct {
	Version    string
	ConfigPath string
	StatePath  string
	Config     *config.Config
	State      *config.State
	Client     *api.Client
	Logger     *log.Logger
	// Updater replaces the binary with newer signed releases; nil disables self-update.
	Updater *update.Updater
	// Telemetry sends an anonymous liveness ping every few hours; nil disables it.
	Telemetry *telemetry.Pinger
}

// ErrRestart is returned by Run after the binary was replaced, so the caller can start the new version.
var ErrRestart = errors.New("binary updated, restarting")

const (
	updateEvery      = 6 * time.Hour
	updateRetryAfter = time.Hour
)

func New(version, cfgPath, statePath string, cfg *config.Config, st *config.State) *Runner {
	r := &Runner{
		Version:    version,
		ConfigPath: cfgPath,
		StatePath:  statePath,
		Config:     cfg,
		State:      st,
		Client:     api.NewClient(cfg.ServerURL, cfg.DeviceToken),
		Logger:     log.New(os.Stdout, "[spanleyd] ", log.LstdFlags),
	}
	r.Client.BeforeUpload = r.checkEnrollment
	return r
}

func (r *Runner) checkEnrollment() error {
	if r.ConfigPath == "" {
		return nil
	}
	return config.CheckEnrollment(r.ConfigPath, r.Config)
}

func (r *Runner) scheduledSync(ctx context.Context) {
	if r.Config.RemoteConfig.Paused {
		return
	}
	if _, err := r.SyncOnce(ctx, collectors.Options{RedactSecrets: r.Config.RemoteConfig.RedactSecrets}); err != nil {
		r.Logger.Printf("sync failed: %v", err)
	}
}

func (r *Runner) Run(ctx context.Context) error {
	r.Logger.Printf("starting spanley daemon v%s for org=%s (%s) device=%s",
		r.Version, r.Config.OrgSlug, r.Config.ServerURL, r.Config.DeviceName)

	if err := r.checkEnrollment(); err != nil {
		return err
	}
	r.heartbeatAndHandleCommands(ctx)
	r.scheduledSync(ctx)

	interval := time.Duration(max(r.Config.RemoteConfig.SyncIntervalSeconds, 5)) * time.Second
	syncTicker := time.NewTicker(interval)
	hbTicker := time.NewTicker(30 * time.Second)
	defer syncTicker.Stop()
	defer hbTicker.Stop()

	// The first check waits a few minutes so a fleet restarting together does not hit GitHub at once.
	var updateC <-chan time.Time
	updateTimer := time.NewTimer(jitter(2*time.Minute, 10*time.Minute))
	defer updateTimer.Stop()
	if r.Updater != nil {
		updateC = updateTimer.C
	}

	for {
		select {
		case <-ctx.Done():
			r.Logger.Println("shutting down")
			return nil
		case <-hbTicker.C:
			if err := r.checkEnrollment(); err != nil {
				return err
			}
			r.heartbeatAndHandleCommands(ctx)
			r.Telemetry.Tick(ctx, time.Now())
			nextInterval := time.Duration(max(r.Config.RemoteConfig.SyncIntervalSeconds, 5)) * time.Second
			if nextInterval != interval {
				interval = nextInterval
				syncTicker.Reset(interval)
				r.Logger.Printf("updated sync interval to %s from remote config", interval)
			}

		case <-syncTicker.C:
			r.scheduledSync(ctx)

		case <-updateC:
			next, err := r.checkForUpdate(ctx)
			if err != nil {
				return err
			}
			if next == 0 {
				updateC = nil
			} else {
				updateTimer.Reset(next)
			}
		}
	}
}

// checkForUpdate installs a newer release if there is one. It returns ErrRestart once the binary was
// replaced, otherwise when to check again (0 to stop checking).
func (r *Runner) checkForUpdate(ctx context.Context) (time.Duration, error) {
	latest, err := r.Updater.Latest(ctx)
	if err != nil {
		r.Logger.Printf("update check failed: %v", err)
		return jitter(updateRetryAfter, updateRetryAfter+15*time.Minute), nil
	}
	if !update.Newer(latest, r.Version) {
		return jitter(updateEvery, updateEvery+30*time.Minute), nil
	}
	r.Logger.Printf("updating spanley v%s to v%s", r.Version, latest)
	if err := r.Updater.Apply(ctx, latest); err != nil {
		if errors.Is(err, update.ErrNotWritable) {
			r.Logger.Printf("automatic updates disabled: %v; update it the way it was installed", err)
			return 0, nil
		}
		r.Logger.Printf("update to v%s failed: %v", latest, err)
		return jitter(updateEvery, updateEvery+30*time.Minute), nil
	}
	r.Logger.Printf("installed v%s, restarting", latest)
	return 0, ErrRestart
}

func jitter(lo, hi time.Duration) time.Duration {
	return lo + rand.N(hi-lo)
}

// Upload budget per HTTP batch.
const (
	maxBatchEvents = 250
	maxBatchBytes  = 2 << 20
	saveEvery      = 30 * time.Second
)

// SyncOnce streams everything new from the watched agents to the server. Collectors read in bounded chunks;
// each chunk's cursor is committed only after the server acknowledged the batch holding its last event, so a
// failed upload, a pause or a crash re-sends those events next time instead of dropping them (the server
// dedupes by event key, so re-sends are harmless).
func (r *Runner) SyncOnce(ctx context.Context, opts collectors.Options) (*api.IngestBatchResponse, error) {
	if !opts.DryRun {
		if err := r.checkEnrollment(); err != nil {
			return &api.IngestBatchResponse{}, err
		}
		lock, err := r.State.BeginSync(r.Config)
		if err != nil {
			return &api.IngestBatchResponse{}, err
		}
		defer lock.Close()
	}
	agents := r.Config.WatchedAgents
	if len(agents) == 0 {
		agents = config.DefaultWatchedAgents()
	}
	up := &uploader{r: r, ctx: ctx, dry: opts.DryRun, lastSave: time.Now()}

	var syncErr error
	var collectionErrors []error
	for _, agent := range agents {
		if syncErr = ctx.Err(); syncErr != nil {
			break
		}
		up.agent = agent
		up.agentStats = agentStats{}
		err := collectors.Stream(ctx, r.State, []string{agent}, opts, up.add, func(agent string, err error) {
			collectionErrors = append(collectionErrors, fmt.Errorf("%s: %w", agent, err))
		})
		if err == nil {
			err = up.flush()
		}
		up.logAgent()
		if err != nil {
			syncErr = err
			break
		}
	}

	if len(collectionErrors) > 0 {
		syncErr = errors.Join(append(collectionErrors, syncErr)...)
	}
	if syncErr == nil && !opts.DryRun {
		if n := r.State.Prune(cursorSourceExists); n > 0 {
			r.Logger.Printf("dropped %d cursors of trace files that no longer exist", n)
		}
	}
	if !opts.DryRun {
		if err := r.State.Save(); err != nil {
			syncErr = errors.Join(syncErr, fmt.Errorf("save cursor state: %w", err))
		}
	}
	if errors.Is(syncErr, api.ErrPaused) {
		r.Config.RemoteConfig.Paused = true
		r.Logger.Printf("server reports collection is paused; nothing was lost, will resume when unpaused")
	}
	up.total.OK = syncErr == nil
	return &up.total, syncErr
}

// cursorSourceExists keeps cursors whose source path (the part from the first '/') still exists.
func cursorSourceExists(key string) bool {
	i := strings.IndexByte(key, '/')
	if i < 0 {
		return true
	}
	_, err := os.Stat(key[i:])
	return !errors.Is(err, os.ErrNotExist)
}

type agentStats struct {
	sessions          map[string]struct{}
	inserted, updated int
	skipped, events   int
	bytes             int64
	batches           int
}

type pendingCursor struct {
	key string
	cur config.FileCursor
}

// uploader buffers emitted units into byte- and event-budgeted batches and commits cursors after acks.
type uploader struct {
	r     *Runner
	ctx   context.Context
	dry   bool
	agent string

	batch       []api.IngestSession
	batchEvents int
	batchBytes  int
	// commits are cursors of units whose events are all in batch (or already acknowledged).
	commits []pendingCursor

	acknowledged map[string]struct{}
	total        api.IngestBatchResponse
	agentStats   agentStats
	lastSave     time.Time
}

func eventBytes(ev *api.IngestEvent) int {
	return len(ev.RawPayload) + len(ev.ContentPreview) + 256
}

func (u *uploader) add(unit collectors.Unit) error {
	if s := unit.Session; s != nil && len(s.Events) > 0 {
		if u.agentStats.sessions == nil {
			u.agentStats.sessions = map[string]struct{}{}
		}
		u.agentStats.sessions[s.ExternalSessionID] = struct{}{}
		u.agentStats.events += len(s.Events)

		start := 0
		for i := range s.Events {
			n := eventBytes(&s.Events[i])
			if u.batchEvents+(i-start) > 0 && (u.batchEvents+(i-start)+1 > maxBatchEvents || u.batchBytes+n > maxBatchBytes) {
				u.appendPart(s, start, i)
				start = i
				if err := u.flush(); err != nil {
					return err
				}
			}
			u.batchBytes += n
		}
		u.appendPart(s, start, len(s.Events))
	}
	if unit.CursorKey != "" {
		if len(u.batch) == 0 {
			u.commit(pendingCursor{unit.CursorKey, unit.Cursor})
		} else {
			u.commits = append(u.commits, pendingCursor{unit.CursorKey, unit.Cursor})
		}
	}
	if u.batchEvents >= maxBatchEvents || u.batchBytes >= maxBatchBytes {
		return u.flush()
	}
	return nil
}

func (u *uploader) appendPart(s *api.IngestSession, from, to int) {
	if from >= to {
		return
	}
	part := *s
	part.Events = s.Events[from:to]
	u.batch = append(u.batch, part)
	u.batchEvents += to - from
}

func (u *uploader) commit(c pendingCursor) {
	if !u.dry {
		u.r.State.Set(c.key, c.cur)
	}
}

// flush uploads the batch and commits the cursors that were waiting on it.
func (u *uploader) flush() error {
	if len(u.batch) > 0 {
		if !u.dry {
			resp, err := u.r.Client.IngestBatch(u.ctx, api.IngestBatchRequest{Sessions: u.batch})
			if err != nil {
				u.r.Logger.Printf("[%s] upload failed (%d events kept for the next sync): %v", u.agent, u.batchEvents, err)
				return err
			}
			// One session can span many acknowledged parts. Count it only once per sync.
			if u.acknowledged == nil {
				u.acknowledged = make(map[string]struct{})
			}
			for _, part := range u.batch {
				u.acknowledged[part.AgentType+"\x00"+part.ExternalSessionID] = struct{}{}
			}
			u.total.SessionsUpserted = len(u.acknowledged)
			u.total.EventsInserted += resp.EventsInserted
			u.total.EventsUpdated += resp.EventsUpdated
			u.total.EventsSkipped += resp.EventsSkipped
			u.total.BytesStored += resp.BytesStored
			if resp.StorageDriver != "" {
				u.total.StorageDriver = resp.StorageDriver
			}
			u.agentStats.inserted += resp.EventsInserted
			u.agentStats.updated += resp.EventsUpdated
			u.agentStats.skipped += resp.EventsSkipped
			u.agentStats.bytes += resp.BytesStored
		}
		u.agentStats.batches++
		clear(u.batch) // drop references to the events so they can be collected
		u.batch, u.batchEvents, u.batchBytes = u.batch[:0], 0, 0
	}
	for _, c := range u.commits {
		u.commit(c)
	}
	u.commits = u.commits[:0]
	if !u.dry && time.Since(u.lastSave) >= saveEvery {
		if err := u.r.State.Save(); err != nil {
			return fmt.Errorf("save cursor state: %w", err)
		}
		u.lastSave = time.Now()
	}
	return nil
}

func (u *uploader) logAgent() {
	st := u.agentStats
	if st.events == 0 {
		return
	}
	if u.dry {
		u.r.Logger.Printf("[%s] dry run: %d events in %d sessions (%d batches)", u.agent, st.events, len(st.sessions), st.batches)
		return
	}
	u.r.Logger.Printf("[%s] %d sessions in %d batches: %d new events, %d updated, %d unchanged, %d bytes",
		u.agent, len(st.sessions), st.batches, st.inserted, st.updated, st.skipped, st.bytes)
}

func (r *Runner) heartbeatAndHandleCommands(ctx context.Context) {
	hb, err := r.Client.Heartbeat(ctx, r.Version, runtime.GOOS, runtime.GOARCH, r.Config.WatchedAgents)
	if err != nil {
		r.Logger.Printf("heartbeat failed: %v", err)
		return
	}

	// Apply remote policy updates from central server (config.Save skips the write when nothing changed).
	if !hb.OK || hb.DeviceID != r.Config.DeviceID {
		r.Logger.Print("missing heartbeat acknowledgement")
		return
	}
	if hb.AuthoritativePause {
		r.Config.CommandPaused = false
	}
	r.Config.RemoteConfig = hb.RemoteConfig
	r.Config.RemoteConfig.Paused = r.Config.RemoteConfig.Paused || r.Config.CommandPaused || hb.Status == "paused"
	if len(hb.WatchedAgents) > 0 {
		r.Config.WatchedAgents = hb.WatchedAgents
	}
	if err := config.SavePolicy(r.ConfigPath, r.Config); err != nil {
		r.Logger.Printf("save heartbeat policy: %v", err)
		return
	}

	if !r.Config.RemoteConfig.AllowRemoteCommands {
		return
	}

	for _, cmd := range hb.PendingCommands {
		// A delayed command must never override newer server policy.
		if hb.AuthoritativePause && (cmd.CommandType == "pause" || cmd.CommandType == "resume") {
			msg := "Collection policy synchronized."
			if (cmd.CommandType == "pause") != r.Config.RemoteConfig.Paused {
				msg = "Superseded by a newer collection policy."
			}
			if err := r.Client.ReportCommandResult(ctx, cmd.ID, "completed", msg, 0); err != nil {
				r.Logger.Printf("failed to report command #%d result: %v", cmd.ID, err)
			}
			continue
		}
		r.executeCommand(ctx, cmd)
	}
}

func (r *Runner) executeCommand(ctx context.Context, cmd api.PendingCommand) {
	r.Logger.Printf("executing scoped remote command #%d (%s)", cmd.ID, cmd.CommandType)

	var (
		output   string
		exitCode int
		status   = "completed"
	)

	switch cmd.CommandType {
	case "diagnostics":
		host, _ := os.Hostname()
		discovered := collectors.DiscoverAll(r.Config.WatchedAgents, collectors.Options{})
		var counts []string
		for _, a := range config.DefaultWatchedAgents() {
			counts = append(counts, fmt.Sprintf("%s=%d", a, len(discovered[a])))
		}
		output = fmt.Sprintf(
			"Spanley Daemon v%s\nHost: %s (%s/%s)\nOrg: %s\nWatched agents: %s\nDiscovered sources: %s\nTracked cursors: %d\nPaused: %v",
			r.Version, host, runtime.GOOS, runtime.GOARCH,
			r.Config.OrgSlug,
			strings.Join(r.Config.WatchedAgents, ", "),
			strings.Join(counts, ", "),
			r.State.Count(),
			r.Config.RemoteConfig.Paused,
		)

	case "list_sources":
		discovered := collectors.DiscoverAll(r.Config.WatchedAgents, collectors.Options{})
		var lines []string
		for agent, list := range discovered {
			lines = append(lines, fmt.Sprintf("[%s] %d sources", agent, len(list)))
			for i, s := range list {
				if i >= 15 {
					lines = append(lines, fmt.Sprintf("  ... +%d more", len(list)-15))
					break
				}
				lines = append(lines, fmt.Sprintf("  %s (%d bytes)", s.Path, s.SizeBytes))
			}
		}
		output = strings.Join(lines, "\n")

	case "sync_now":
		if r.Config.RemoteConfig.Paused {
			status, exitCode, output = "failed", 1, "collection paused"
			break
		}
		res, err := r.SyncOnce(ctx, collectors.Options{
			RedactSecrets: r.Config.RemoteConfig.RedactSecrets,
		})
		if err != nil {
			status = "failed"
			exitCode = 1
			output = "sync error: " + err.Error()
		} else {
			output = fmt.Sprintf("Synced %d sessions, %d new events, %d updated, %d unchanged (%d bytes)",
				res.SessionsUpserted, res.EventsInserted, res.EventsUpdated, res.EventsSkipped, res.BytesStored)
		}

	case "pause":
		r.Config.CommandPaused = true
		r.Config.RemoteConfig.Paused = true
		if err := config.SavePolicy(r.ConfigPath, r.Config); err != nil {
			status, exitCode, output = "failed", 1, err.Error()
			break
		}
		output = "Trace collection paused on this device."

	case "resume":
		r.Config.CommandPaused = false
		r.Config.RemoteConfig.Paused = false
		if err := config.SavePolicy(r.ConfigPath, r.Config); err != nil {
			status, exitCode, output = "failed", 1, err.Error()
			break
		}
		output = "Trace collection resumed on this device."

	default:
		status = "failed"
		exitCode = 2
		output = "unsupported or disallowed remote command: " + cmd.CommandType
	}

	if r.Config.RemoteConfig.RedactSecrets {
		output = redact.String(output)
	}
	if err := r.Client.ReportCommandResult(ctx, cmd.ID, status, output, exitCode); err != nil {
		r.Logger.Printf("failed to report command #%d result: %v", cmd.ID, err)
	}
}
