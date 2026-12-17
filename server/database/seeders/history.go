package seeders

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/spanley"
)

// Background engineers and their machines, so the demo workspace looks like a real team rather than a handful of laptops.
var fleet = []struct {
	Name, Dept, Title, Host, OS string
	Team                        int // index into the teams slice passed to seedFleet
	Projects                    []string
}{
	{"Noah Kim", "Engineering", "Senior Backend Engineer", "noah-mbp.local", "darwin", 1, []string{"billing-api", "auth-service"}},
	{"Sofia Rossi", "Engineering", "Frontend Engineer", "sofia-mbp.local", "darwin", 1, []string{"customer-portal", "design-system"}},
	{"Mateo Garcia", "Engineering", "Site Reliability Engineer", "mateo-linux", "linux", 0, []string{"infra-terraform", "realtime-hub"}},
	{"Hana Sato", "AI Engineering", "ML Engineer", "hana-gpu-01", "linux", 2, []string{"agent-evals", "data-pipeline"}},
	{"Omar Haddad", "Engineering", "Staff Engineer", "omar-mbp.local", "darwin", 0, []string{"realtime-hub", "search-indexer"}},
	{"Chloe Martin", "Engineering", "Mobile Engineer", "chloe-mbp.local", "darwin", 1, []string{"mobile-app", "design-system"}},
	{"Lucas Silva", "Engineering", "Platform Engineer", "lucas-ws", "linux", 0, []string{"infra-terraform", "auth-service"}},
	{"Aisha Bello", "AI Engineering", "Applied Scientist", "aisha-mbp.local", "darwin", 2, []string{"agent-evals", "search-indexer"}},
	{"Ethan Brooks", "Engineering", "Full-Stack Engineer", "ethan-mba.local", "darwin", 1, []string{"customer-portal", "billing-api"}},
	{"Yuki Tanaka", "Engineering", "Data Engineer", "yuki-linux", "linux", 2, []string{"data-pipeline", "search-indexer"}},
	{"Grace Okafor", "Engineering", "Engineering Manager", "grace-mbp.local", "darwin", 1, []string{"customer-portal", "mobile-app"}},
	{"Daniel Weber", "Engineering", "Security Engineer", "daniel-mbp.local", "darwin", 0, []string{"auth-service", "infra-terraform"}},
	{"Isabel Costa", "Engineering", "Frontend Engineer", "isabel-mbp.local", "darwin", 1, []string{"design-system", "customer-portal"}},
	{"Ravi Kumar", "AI Engineering", "Senior ML Engineer", "ravi-h100", "linux", 2, []string{"agent-evals", "data-pipeline"}},
	{"Zoe Turner", "Engineering", "Backend Engineer", "zoe-mbp.local", "darwin", 1, []string{"billing-api", "search-indexer"}},
	{"Felix Wagner", "Engineering", "Infrastructure Engineer", "felix-ws", "linux", 0, []string{"realtime-hub", "infra-terraform"}},
	{"Amara Nwosu", "Engineering", "Mobile Engineer", "amara-mbp.local", "darwin", 1, []string{"mobile-app", "auth-service"}},
	{"Jonas Berg", "Engineering", "Senior Engineer", "jonas-mbp.local", "darwin", 0, []string{"search-indexer", "data-pipeline"}},
	{"Mei Lin", "AI Engineering", "Research Engineer", "mei-gpu-02", "linux", 2, []string{"agent-evals", "realtime-hub"}},
}

var projectTasks = map[string][]string{
	"billing-api":     {"Add proration support to subscription upgrades", "Backfill missing invoice line items for EU customers", "Move usage metering to an outbox table", "Add retries with jitter to the Stripe client", "Split invoice PDF rendering into a worker", "Fix rounding drift in multi-currency totals"},
	"auth-service":    {"Rotate JWT signing keys without downtime", "Add WebAuthn passkey registration flow", "Rate limit password reset by IP and account", "Migrate session store from Redis to Postgres", "Add SCIM group sync endpoint", "Harden OAuth state parameter validation"},
	"customer-portal": {"Rebuild the usage page with server components", "Fix hydration mismatch on the billing tab", "Add CSV export to the audit log table", "Virtualize the invoices list for large accounts", "Replace moment.js with date-fns", "Add empty states to project settings"},
	"design-system":   {"Add a Combobox component with async search", "Audit color tokens for WCAG AA contrast", "Port Dialog to the new focus-trap primitive", "Write visual regression tests for Button", "Add density variants to DataTable"},
	"infra-terraform": {"Split the VPC module into per-region stacks", "Add budget alerts for the staging account", "Move RDS to gp3 storage with provisioned IOPS", "Tag all resources with cost-center labels", "Add a Karpenter node pool for GPU jobs", "Pin provider versions across modules"},
	"realtime-hub":    {"Add backpressure to the WebSocket writer", "Shard presence state by room hash", "Reduce p99 fanout latency under 10k sockets", "Replace the ping loop with a timer wheel", "Add graceful drain on SIGTERM"},
	"agent-evals":     {"Add a pass@k scorer for code generation tasks", "Cache model responses by prompt hash", "Parallelize the eval runner across GPUs", "Add a regression report for tool-call accuracy", "Track token cost per eval suite", "Add a held-out split for SWE tasks"},
	"data-pipeline":   {"Convert nightly batch to incremental dbt models", "Deduplicate late-arriving Kafka events", "Add data quality checks to the orders table", "Partition the events table by day", "Backfill 90 days of product analytics"},
	"search-indexer":  {"Switch embeddings to a smaller multilingual model", "Add hybrid BM25 and vector ranking", "Reindex without downtime using aliases", "Fix stale results after document deletes", "Add synonyms for product names"},
	"mobile-app":      {"Fix crash on cold start with expired tokens", "Add offline mode for the activity feed", "Migrate navigation to the new router", "Reduce bundle size by lazy-loading charts", "Add push notification preferences screen"},
}

type agentProfile struct {
	Agent, Version string
	Models         []string
	Tools          []string
	Weight         int
}

var agentProfiles = []agentProfile{
	{models.AgentClaudeCode, "2.1.44", []string{"claude-sonnet-4-6", "claude-sonnet-4-6", "claude-opus-4-6"}, []string{"Read", "Edit", "Bash", "Grep", "Write"}, 46},
	{models.AgentCodex, "0.91.2", []string{"gpt-5.3-codex"}, []string{"shell", "apply_patch", "read_file"}, 24},
	{models.AgentAntigravity, "2.4.0", []string{"gemini-3-pro"}, []string{"view_file", "write_file", "run_command"}, 13},
	{models.AgentOpenCode, "1.4.8", []string{"claude-opus-4-6", "gpt-5.3-codex"}, []string{"read", "edit", "bash"}, 10},
	{models.AgentClaudeCowork, "cowork-1.8", []string{"claude-sonnet-4-6"}, []string{"workspace_read", "workspace_write"}, 7},
}

func pickAgent(r *rand.Rand) agentProfile {
	n := r.IntN(100)
	for _, p := range agentProfiles {
		if n < p.Weight {
			return p
		}
		n -= p.Weight
	}
	return agentProfiles[0]
}

func seedFleet(ctx context.Context, org *models.Organization, teams []*models.Team, pwHash string, enrollmentTokenID int64, now time.Time) ([]*models.Device, [][]string, error) {
	r := rand.New(rand.NewPCG(7, 11))
	var devices []*models.Device
	var projects [][]string
	for i, f := range fleet {
		email := strings.ToLower(strings.Fields(f.Name)[0]) + "@acme.dev"
		u := models.User{Name: f.Name, Email: email, EmailVerifiedAt: &now, Password: &pwHash, LastActiveAt: &now}
		if err := model.Create(ctx, &u); err != nil {
			return nil, nil, err
		}
		dept, title := f.Dept, f.Title
		if _, err := spanley.AddMemberToOrganization(ctx, org, &u, models.RoleMember, &dept, &title, nil); err != nil {
			return nil, nil, err
		}
		if err := model.Create(ctx, &models.TeamMember{OrganizationID: org.ID, TeamID: teams[f.Team].ID, UserID: u.ID, Role: "member"}); err != nil {
			return nil, nil, err
		}

		// Most of the fleet checked in within the online window; a few laptops are closed.
		ago := time.Duration(1+r.IntN(12)) * time.Minute
		if i%6 == 5 {
			ago = time.Duration(2+r.IntN(30)) * time.Hour
		}
		seen := now.Add(-ago)
		arch := "arm64"
		if f.OS == "linux" {
			arch = "amd64"
		}
		ip := fmt.Sprintf("10.24.%d.%d", 1+i/8, 20+i)
		_, pfx, h, _ := spanley.GenerateToken(spanley.PrefixDeviceToken)
		d := models.Device{
			OrganizationID:    org.ID,
			UserID:            &u.ID,
			EnrollmentTokenID: &enrollmentTokenID,
			Name:              f.Host,
			Hostname:          f.Host,
			OS:                f.OS,
			Arch:              arch,
			OSUsername:        "dev",
			GitEmail:          &email,
			DaemonVersion:     "0.1.0",
			TokenPrefix:       pfx,
			TokenHash:         h,
			Scopes:            db.NewJSON(models.AllDeviceScopes()),
			Status:            "active",
			WatchedAgents:     db.NewJSON(models.AllAgentTypes()),
			RemoteConfig:      db.NewJSON(models.DefaultDeviceRemoteConfig()),
			LastSeenAt:        &seen,
			LastIP:            &ip,
		}
		if err := model.Create(ctx, &d); err != nil {
			return nil, nil, err
		}
		devices = append(devices, &d)
		projects = append(projects, f.Projects)
	}
	return devices, projects, nil
}

// seedHistory generates 30 days of sessions with a weekday rhythm and a gentle adoption ramp. Sessions end at
// least three hours ago so the hand-written sessions stay on top of the recent lists.
func seedHistory(ctx context.Context, store *spanley.TraceStore, org *models.Organization, devices []*models.Device, projects [][]string, now time.Time) (int, error) {
	r := rand.New(rand.NewPCG(42, 2026))
	raw := func(m map[string]any) json.RawMessage {
		b, _ := json.Marshal(m)
		return b
	}
	total := 0
	for di, dev := range devices {
		var batch []spanley.IngestSessionInput
		for day := 29; day >= 0; day-- {
			date := now.AddDate(0, 0, -day)
			weekend := date.Weekday() == time.Saturday || date.Weekday() == time.Sunday
			rate := 2.2 + 3.4*(1-float64(day)/29)
			if weekend {
				rate *= 0.15
			}
			count := int(rate)
			if r.Float64() < rate-float64(count) {
				count++
			}
			for s := 0; s < count; s++ {
				p := pickAgent(r)
				mdl := p.Models[r.IntN(len(p.Models))]
				project := projects[di][r.IntN(len(projects[di]))]
				tasks := projectTasks[project]
				title := tasks[r.IntN(len(tasks))]

				start := time.Date(date.Year(), date.Month(), date.Day(), 8+r.IntN(10), r.IntN(60), 0, 0, time.UTC)
				if latest := now.Add(-3 * time.Hour); start.After(latest.Add(-2 * time.Hour)) {
					start = latest.Add(-time.Duration(2+r.IntN(240)) * time.Minute)
				}
				ext := fmt.Sprintf("%s-%04x%04x-%d-%d", p.Agent, r.IntN(1<<16), r.IntN(1<<16), di, total)
				events := []spanley.IngestEventInput{{
					EventKey: "e:0", Sequence: 1, EventType: "user_message", Role: "user",
					ContentPreview: title + ".", OccurredAt: &start,
					RawPayload: raw(map[string]any{"type": "user", "content": title}),
				}}
				steps := 4 + r.IntN(9)
				window := 18000 + r.IntN(30000)
				at := start
				for k := 1; k <= steps; k++ {
					at = at.Add(time.Duration(20+r.IntN(160)) * time.Second)
					t := at
					window += 6000 + r.IntN(22000)
					cached := window * (70 + r.IntN(25)) / 100
					ev := spanley.IngestEventInput{
						EventKey: fmt.Sprintf("e:%d", k), Sequence: int64(k + 1), Role: "assistant", Model: mdl,
						InputTokens: int64(window - cached), CacheReadTokens: int64(cached), OutputTokens: int64(250 + r.IntN(3800)),
						SourceOffset: int64(k * 1400), OccurredAt: &t,
					}
					if k == steps {
						ev.EventType = "assistant_message"
						ev.ContentPreview = "Done. " + title + " is implemented and the test suite passes."
						ev.RawPayload = raw(map[string]any{"type": "assistant", "model": mdl})
					} else {
						tool := p.Tools[r.IntN(len(p.Tools))]
						ev.EventType = "tool_use"
						ev.ToolName = tool
						ev.ContentPreview = tool + " in " + project
						ev.RawPayload = raw(map[string]any{"type": "tool_use", "name": tool})
					}
					events = append(events, ev)
				}
				batch = append(batch, spanley.IngestSessionInput{
					AgentType: p.Agent, ExternalSessionID: ext, Title: title,
					SourcePath:       "/" + project + "/" + ext + ".jsonl",
					WorkingDirectory: "/home/dev/code/" + project, ProjectName: project,
					GitRepo: "acme/" + project, GitBranch: "feat/" + strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(title)[:3], "-")), "'", ""),
					ModelName: mdl, AgentVersion: p.Version, Status: "completed",
					StartedAt: &start, LastActivityAt: &at, Events: events,
				})
				total++
			}
		}
		seen := dev.LastSeenAt
		if _, err := spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, org, dev, spanley.IngestBatchRequest{Sessions: batch}); err != nil {
			return total, fmt.Errorf("seed history for %s: %w", dev.Hostname, err)
		}
		// Ingest marks the device as just seen; keep the seeded check-in time so some laptops show as offline.
		if _, err := db.Table("devices").WhereEq("id", dev.ID).Update(ctx, db.Values{"last_seen_at": seen}); err != nil {
			return total, err
		}
	}
	return total, nil
}
