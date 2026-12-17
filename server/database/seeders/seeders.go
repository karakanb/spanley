package seeders

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/spanley"
)

var All = []laravel.Seeder{
	{Name: "database", Run: database, WithoutEvents: true},
}

func database(ctx context.Context) error {
	if services.From(ctx).Production {
		return fmt.Errorf("demo seeding is disabled outside local and testing environments")
	}
	// Idempotent check: skip if demo admin already exists.
	if exists, _ := model.Query[models.User]().WhereEq("email", "admin@spanley.dev").Exists(ctx); exists {
		return nil
	}

	pwHash, err := hash.Make(ctx, "password123")
	if err != nil {
		return err
	}

	now := time.Now().UTC()

	admin := models.User{
		Name:            "Alex Rivera",
		Email:           "admin@spanley.dev",
		EmailVerifiedAt: &now,
		Password:        &pwHash,

		LastActiveAt: &now,
	}
	if err := model.Create(ctx, &admin); err != nil {
		return err
	}

	domain := "acme.dev"
	org, err := spanley.CreateOrganizationForUser(ctx, &admin, "Acme Engineering", &domain)
	if err != nil {
		return err
	}

	// Create teams.
	platformDesc := "Core infrastructure, distributed systems, and developer tooling"
	productDesc := "Web platform, API services, and customer experiences"
	aiDesc := "Coding agents, evaluation pipelines, and LLM observability"

	platformTeam := models.Team{OrganizationID: org.ID, Name: "Platform Engineering", Slug: "platform-engineering", Description: &platformDesc}
	productTeam := models.Team{OrganizationID: org.ID, Name: "Product Engineering", Slug: "product-engineering", Description: &productDesc}
	aiTeam := models.Team{OrganizationID: org.ID, Name: "AI & Applied ML", Slug: "ai-applied-ml", Description: &aiDesc}
	for _, t := range []*models.Team{&platformTeam, &productTeam, &aiTeam} {
		if err := model.Create(ctx, t); err != nil {
			return err
		}
	}
	_ = model.Create(ctx, &models.TeamMember{OrganizationID: org.ID, TeamID: platformTeam.ID, UserID: admin.ID, Role: "lead"})

	// Create teammates.
	type seedMember struct {
		Name, Email, Role, Dept, Title string
		TeamID                         int64
	}
	teammates := []seedMember{
		{"Maya Chen", "maya@acme.dev", models.RoleAdmin, "Engineering", "Staff Infrastructure Engineer", platformTeam.ID},
		{"Liam O'Connor", "liam@acme.dev", models.RoleMember, "Engineering", "Senior Full-Stack Engineer", productTeam.ID},
		{"Priya Patel", "priya@acme.dev", models.RoleMember, "AI Engineering", "Principal ML Engineer", aiTeam.ID},
		{"Elena Novak", "elena@acme.dev", models.RoleMember, "Engineering", "Backend Engineer", productTeam.ID},
	}

	users := []*models.User{&admin}
	for _, tm := range teammates {
		u := models.User{
			Name:            tm.Name,
			Email:           tm.Email,
			EmailVerifiedAt: &now,
			Password:        &pwHash,
			LastActiveAt:    &now,
		}
		if err := model.Create(ctx, &u); err != nil {
			return err
		}
		dept, title := tm.Dept, tm.Title
		if _, err := spanley.AddMemberToOrganization(ctx, org, &u, tm.Role, &dept, &title, nil); err != nil {
			return err
		}
		_ = model.Create(ctx, &models.TeamMember{OrganizationID: org.ID, TeamID: tm.TeamID, UserID: u.ID, Role: "member"})
		uCopy := u
		users = append(users, &uCopy)
	}

	// Create a default MDM Enrollment Token.
	_, enrPrefix, enrHash, _ := spanley.GenerateToken(spanley.PrefixEnrollmentToken)
	exp := now.AddDate(0, 3, 0)
	enrTok := models.EnrollmentToken{
		OrganizationID:  org.ID,
		CreatedByUserID: &admin.ID,
		Name:            "Jamf Pro — Engineering Fleet",
		TokenPrefix:     enrPrefix,
		TokenHash:       enrHash,
		Scopes:          db.NewJSON(models.AllDeviceScopes()),
		UsesCount:       24,
		ExpiresAt:       &exp,
	}
	_ = model.Create(ctx, &enrTok)

	// Create pending invitation.
	invTok, _ := spanley.GenerateHex(24)
	_ = model.Create(ctx, &models.OrganizationInvitation{
		OrganizationID:  org.ID,
		TeamID:          &aiTeam.ID,
		InvitedByUserID: &admin.ID,
		Email:           "jordan.lee@acme.dev",
		Role:            models.RoleMember,
		Token:           invTok,
		ExpiresAt:       now.AddDate(0, 0, 14),
	})

	// Configure a Google Workspace preview connection.
	adminEmail := "it-admin@acme.dev"
	_ = model.Create(ctx, &models.GoogleWorkspaceConnection{
		OrganizationID:     org.ID,
		Domain:             "acme.dev",
		AdminEmail:         &adminEmail,
		AutoProvisionUsers: true,
		AutoSyncGroups:     true,
		DefaultRole:        models.RoleMember,
		SyncStatus:         "idle",
	})

	// Create devices.
	type seedDev struct {
		User     *models.User
		Name     string
		Hostname string
		OS       string
		Arch     string
		Ago      time.Duration
	}
	seedDevs := []seedDev{
		{users[0], "Alex's MacBook Pro M4", "alex-mbp.local", "darwin", "arm64", 2 * time.Minute},
		{users[1], "Maya's MacBook Pro M3 Max", "maya-mbp.local", "darwin", "arm64", 5 * time.Minute},
		{users[2], "Liam's Dev Workstation", "liam-linux-ws", "linux", "amd64", 12 * time.Minute},
		{users[3], "Priya's GPU Box", "priya-h100-dev", "linux", "amd64", 45 * time.Minute},
		{users[4], "Elena's MacBook Air", "elena-mba.local", "darwin", "arm64", 3 * time.Hour},
	}

	var devices []*models.Device
	for _, sd := range seedDevs {
		_, pfx, h, _ := spanley.GenerateToken(spanley.PrefixDeviceToken)
		seen := now.Add(-sd.Ago)
		ip := "10.24.0.14"
		email := sd.User.Email
		d := models.Device{
			OrganizationID:    org.ID,
			UserID:            &sd.User.ID,
			EnrollmentTokenID: &enrTok.ID,
			Name:              sd.Name,
			Hostname:          sd.Hostname,
			OS:                sd.OS,
			Arch:              sd.Arch,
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
			return err
		}
		dCopy := d
		devices = append(devices, &dCopy)
	}

	// Seed rich coding agent sessions across all 5 coding agents over the last 10 days.
	store := spanley.NewTraceStore("s3", false)
	type seedSession struct {
		DeviceIdx int
		Agent     string
		ExtID     string
		Title     string
		Source    string
		Workdir   string
		Project   string
		Repo      string
		Branch    string
		Model     string
		Version   string
		DaysAgo   int
		Events    []spanley.IngestEventInput
	}

	mkRaw := func(m map[string]any) json.RawMessage {
		b, _ := json.Marshal(m)
		return b
	}

	ts := func(daysAgo, minsOffset int) *time.Time {
		t := now.AddDate(0, 0, -daysAgo).Add(-time.Duration(minsOffset) * time.Minute)
		return &t
	}

	sessionsToSeed := []seedSession{
		{
			DeviceIdx: 0, Agent: models.AgentClaudeCode, ExtID: "cc-9a4e1f20-88b1-4a9c",
			Title:   "Refactor PostgreSQL connection pooling and add pgBouncer metrics",
			Source:  "/Users/alex/.claude/projects/-Users-alex-code-billing-api/cc-9a4e1f20-88b1-4a9c.jsonl",
			Workdir: "/Users/alex/code/billing-api", Project: "billing-api", Repo: "acme/billing-api", Branch: "feat/pg-pool-metrics",
			Model: "claude-sonnet-4-6", Version: "2.1.44", DaysAgo: 0,
			Events: []spanley.IngestEventInput{
				{EventKey: "off:0", Sequence: 1, EventType: "user_message", Role: "user", ContentPreview: "Audit our Postgres pool settings in internal/db/pool.go and expose Prometheus pool saturation gauges.", SourceOffset: 0, OccurredAt: ts(0, 48), RawPayload: mkRaw(map[string]any{"type": "user", "sessionId": "cc-9a4e1f20-88b1-4a9c", "cwd": "/Users/alex/code/billing-api", "gitBranch": "feat/pg-pool-metrics", "message": map[string]any{"role": "user", "content": "Audit our Postgres pool settings in internal/db/pool.go and expose Prometheus pool saturation gauges."}})},
				{EventKey: "off:412", Sequence: 2, EventType: "tool_use", Role: "assistant", Model: "claude-sonnet-4-6", ToolName: "Read", ContentPreview: "Read internal/db/pool.go (lines 1-140)", InputTokens: 14820, OutputTokens: 320, CacheReadTokens: 8200, SourceOffset: 412, OccurredAt: ts(0, 47), RawPayload: mkRaw(map[string]any{"type": "assistant", "tool": "Read", "input": map[string]any{"file_path": "internal/db/pool.go"}})},
				{EventKey: "off:1920", Sequence: 3, EventType: "tool_use", Role: "assistant", Model: "claude-sonnet-4-6", ToolName: "Edit", ContentPreview: "Updated MaxConns=40, MaxConnIdleTime=5m and registered db_pool_wait_duration_seconds histogram.", InputTokens: 19200, OutputTokens: 1140, CacheReadTokens: 14100, SourceOffset: 1920, OccurredAt: ts(0, 44), RawPayload: mkRaw(map[string]any{"type": "assistant", "tool": "Edit", "input": map[string]any{"file_path": "internal/db/pool.go", "summary": "Register Prometheus pool gauges and tune MaxConns"}})},
				{EventKey: "off:4180", Sequence: 4, EventType: "tool_use", Role: "assistant", Model: "claude-sonnet-4-6", ToolName: "Bash", ContentPreview: "go test ./internal/db/... -race -count=1 -> PASS (0.84s)", InputTokens: 21400, OutputTokens: 480, CacheReadTokens: 18500, SourceOffset: 4180, OccurredAt: ts(0, 41), RawPayload: mkRaw(map[string]any{"type": "assistant", "tool": "Bash", "command": "go test ./internal/db/... -race -count=1", "exit_code": 0})},
				{EventKey: "off:5890", Sequence: 5, EventType: "assistant_message", Role: "assistant", Model: "claude-sonnet-4-6", ContentPreview: "Done! Pool saturation gauges (`db_pool_acquired_conns`, `db_pool_wait_duration_seconds`) are wired to `/metrics` and all race tests pass.", InputTokens: 22100, OutputTokens: 610, CacheReadTokens: 20100, SourceOffset: 5890, OccurredAt: ts(0, 40), RawPayload: mkRaw(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "model": "claude-sonnet-4-6", "content": "Done! Pool saturation gauges are wired to /metrics and all race tests pass."}})},
			},
		},
		{
			DeviceIdx: 1, Agent: models.AgentAntigravity, ExtID: "ag-fbcf6e90-eb03-43fb-beef",
			Title:   "Build multi-region S3 replication Terraform module with KMS encryption",
			Source:  "/Users/maya/.gemini/antigravity-cli/brain/fbcf6e90-eb03-43fb-beef/.system_generated/logs/transcript.jsonl",
			Workdir: "/Users/maya/code/infra-terraform", Project: "infra-terraform", Repo: "acme/infra-terraform", Branch: "feat/s3-crr-kms",
			Model: "gemini-3-pro", Version: "2.4.0", DaysAgo: 0,
			Events: []spanley.IngestEventInput{
				{EventKey: "step:0", Sequence: 1, EventType: "user_message", Role: "user", ContentPreview: "Create a reusable Terraform module under modules/s3-replicated-bucket with cross-region replication from us-east-1 to eu-central-1 using customer-managed KMS keys.", SourceOffset: 0, OccurredAt: ts(0, 95), RawPayload: mkRaw(map[string]any{"step_index": 0, "type": "USER_INPUT", "content": "Create a reusable Terraform module under modules/s3-replicated-bucket with cross-region replication."})},
				{EventKey: "step:1", Sequence: 2, EventType: "tool_use", Role: "assistant", Model: "gemini-3-pro", ToolName: "write_file", ContentPreview: "Created modules/s3-replicated-bucket/main.tf with versioning, KMS SSE, and replication IAM policy.", InputTokens: 28400, OutputTokens: 2420, CacheReadTokens: 16200, SourceOffset: 520, OccurredAt: ts(0, 92), RawPayload: mkRaw(map[string]any{"step_index": 1, "type": "PLANNER_RESPONSE", "tool_calls": []string{"write_file"}, "input_tokens": 28400, "output_tokens": 2420})},
				{EventKey: "step:2", Sequence: 3, EventType: "tool_use", Role: "assistant", Model: "gemini-3-pro", ToolName: "run_command", ContentPreview: "terraform fmt -check && terraform validate -> Success! The configuration is valid.", InputTokens: 31200, OutputTokens: 540, CacheReadTokens: 26800, SourceOffset: 3180, OccurredAt: ts(0, 89), RawPayload: mkRaw(map[string]any{"step_index": 2, "type": "PLANNER_RESPONSE", "tool_calls": []string{"run_command"}, "exit_code": 0})},
				{EventKey: "step:3", Sequence: 4, EventType: "assistant_message", Role: "assistant", Model: "gemini-3-pro", ContentPreview: "The `s3-replicated-bucket` module is ready with strict TLS bucket policies, KMS cross-region grants, and validation passing.", InputTokens: 32500, OutputTokens: 780, CacheReadTokens: 29100, SourceOffset: 4410, OccurredAt: ts(0, 88), RawPayload: mkRaw(map[string]any{"step_index": 3, "type": "PLANNER_RESPONSE", "content": "The s3-replicated-bucket module is ready."})},
			},
		},
		{
			DeviceIdx: 2, Agent: models.AgentCodex, ExtID: "codex-01a274c6-9075-7ff0-9ee6",
			Title:   "Fix race condition in WebSocket presence fanout and add load benchmark",
			Source:  "/home/liam/.codex/sessions/2026/12/14/rollout-2026-12-14T16-38-19-01a274c6.jsonl",
			Workdir: "/home/liam/src/realtime-hub", Project: "realtime-hub", Repo: "acme/realtime-hub", Branch: "fix/ws-fanout-race",
			Model: "gpt-5.3-codex", Version: "0.91.2", DaysAgo: 1,
			Events: []spanley.IngestEventInput{
				{EventKey: "ord:0", Sequence: 1, EventType: "system", Role: "system", ContentPreview: "Codex session started in /home/liam/src/realtime-hub on branch fix/ws-fanout-race", SourceOffset: 0, OccurredAt: ts(1, 180), RawPayload: mkRaw(map[string]any{"type": "session_meta", "payload": map[string]any{"cwd": "/home/liam/src/realtime-hub", "cli_version": "0.91.2"}})},
				{EventKey: "ord:1", Sequence: 2, EventType: "user_message", Role: "user", ContentPreview: "We're seeing sporadic concurrent map writes in hub/presence.go under 5k concurrent sockets. Find and fix the lock ordering issue.", SourceOffset: 380, OccurredAt: ts(1, 179), RawPayload: mkRaw(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "Fix concurrent map write in hub/presence.go"}})},
				{EventKey: "ord:2", Sequence: 3, EventType: "thinking", Role: "assistant", Model: "gpt-5.3-codex", ContentPreview: "Inspecting hub/presence.go: Broadcast() reads room.clients outside RLock while Disconnect() mutates the map during ping timeout.", InputTokens: 16400, OutputTokens: 890, CacheReadTokens: 9800, SourceOffset: 940, OccurredAt: ts(1, 177), RawPayload: mkRaw(map[string]any{"type": "response_item", "payload": map[string]any{"type": "reasoning", "summary": "Lock ordering analysis"}})},
				{EventKey: "ord:3", Sequence: 4, EventType: "tool_use", Role: "assistant", Model: "gpt-5.3-codex", ToolName: "apply_patch", ContentPreview: "Snapshot client slice under RLock before writing frames; added BenchmarkFanout5K.", InputTokens: 21800, OutputTokens: 1650, CacheReadTokens: 15200, SourceOffset: 2420, OccurredAt: ts(1, 174), RawPayload: mkRaw(map[string]any{"type": "response_item", "payload": map[string]any{"type": "custom_tool_call", "name": "apply_patch"}})},
				{EventKey: "ord:4", Sequence: 5, EventType: "assistant_message", Role: "assistant", Model: "gpt-5.3-codex", ContentPreview: "Fixed the race by snapshotting active subscribers under `RWMutex.RLock()` and releasing before frame writes. `go test -race ./...` passed 10/10 runs.", InputTokens: 24900, OutputTokens: 540, CacheReadTokens: 19400, SourceOffset: 4820, OccurredAt: ts(1, 172), RawPayload: mkRaw(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "assistant"}})},
			},
		},
		{
			DeviceIdx: 3, Agent: models.AgentOpenCode, ExtID: "oc-ses_01k9x8p4w2m7n5q1",
			Title:   "Implement streaming tool-call evaluator with latency histograms",
			Source:  "/home/priya/.local/share/opencode/opencode.db#session:oc-ses_01k9x8p4w2m7n5q1",
			Workdir: "/home/priya/ml/agent-evals", Project: "agent-evals", Repo: "acme/agent-evals", Branch: "feat/streaming-evals",
			Model: "claude-opus-4-6", Version: "1.4.8", DaysAgo: 1,
			Events: []spanley.IngestEventInput{
				{EventKey: "msg:1", Sequence: 1, EventType: "user_message", Role: "user", ContentPreview: "Add a streaming evaluator harness that scores tool call precision and records P50/P95/P99 time-to-first-tool-call.", SourceOffset: 1, OccurredAt: ts(1, 60), RawPayload: mkRaw(map[string]any{"table": "message", "role": "user", "session_id": "oc-ses_01k9x8p4w2m7n5q1"})},
				{EventKey: "msg:2", Sequence: 2, EventType: "tool_use", Role: "assistant", Model: "claude-opus-4-6", ToolName: "edit", ContentPreview: "Updated evals/runner.py with streaming callback hooks and HDR histogram percentile reporter.", InputTokens: 34200, OutputTokens: 2890, CacheReadTokens: 22100, CacheWriteTokens: 4200, SourceOffset: 2, OccurredAt: ts(1, 56), RawPayload: mkRaw(map[string]any{"table": "part", "type": "tool", "tool": "edit"})},
				{EventKey: "msg:3", Sequence: 3, EventType: "assistant_message", Role: "assistant", Model: "claude-opus-4-6", ContentPreview: "Implemented streaming tool-call scoring in `evals/runner.py` with P50/P95/P99 latency output and 18 passing pytest cases.", InputTokens: 38100, OutputTokens: 920, CacheReadTokens: 31400, SourceOffset: 3, OccurredAt: ts(1, 52), RawPayload: mkRaw(map[string]any{"table": "message", "role": "assistant"})},
			},
		},
		{
			DeviceIdx: 4, Agent: models.AgentClaudeCowork, ExtID: "local_e89ba05d-3d1b-4925-89b7",
			Title:   "Draft Q4 security compliance evidence pack from SOC2 control folders",
			Source:  "/Users/elena/Library/Application Support/Claude/local-agent-mode-sessions/org/usr/local_e89ba05d/audit.jsonl",
			Workdir: "/Users/elena/Documents/SOC2-Q4-Evidence", Project: "SOC2-Q4-Evidence", Repo: "acme/security-docs", Branch: "main",
			Model: "claude-sonnet-4-6", Version: "cowork-1.8", DaysAgo: 2,
			Events: []spanley.IngestEventInput{
				{EventKey: "cw:0", Sequence: 1, EventType: "user_message", Role: "user", ContentPreview: "Review the access-control exports in this folder and generate a clean SOC2 CC6.1 evidence summary markdown table.", SourceOffset: 0, OccurredAt: ts(2, 240), RawPayload: mkRaw(map[string]any{"type": "user", "cowork": true, "sessionId": "local_e89ba05d-3d1b-4925-89b7"})},
				{EventKey: "cw:1", Sequence: 2, EventType: "tool_use", Role: "assistant", Model: "claude-sonnet-4-6", ToolName: "workspace_read", ContentPreview: "Scanned 14 access review CSV files in SOC2-Q4-Evidence/iam-exports/", InputTokens: 18900, OutputTokens: 760, CacheReadTokens: 6400, SourceOffset: 490, OccurredAt: ts(2, 238), RawPayload: mkRaw(map[string]any{"type": "tool_use", "name": "workspace_read", "files": 14})},
				{EventKey: "cw:2", Sequence: 3, EventType: "assistant_message", Role: "assistant", Model: "claude-sonnet-4-6", ContentPreview: "Generated `CC6.1-evidence-summary.md` verifying 100% MFA coverage across 482 Google Workspace accounts and 0 stale admin tokens.", InputTokens: 24100, OutputTokens: 1480, CacheReadTokens: 17900, SourceOffset: 2150, OccurredAt: ts(2, 235), RawPayload: mkRaw(map[string]any{"type": "assistant", "summary": "Generated CC6.1 evidence summary"})},
			},
		},
		{
			DeviceIdx: 0, Agent: models.AgentClaudeCode, ExtID: "cc-7b12c09f-22a4-4f10",
			Title:   "Add Stripe webhook idempotency keys and replay protection tests",
			Source:  "/Users/alex/.claude/projects/-Users-alex-code-billing-api/cc-7b12c09f-22a4-4f10.jsonl",
			Workdir: "/Users/alex/code/billing-api", Project: "billing-api", Repo: "acme/billing-api", Branch: "feat/webhook-idempotency",
			Model: "claude-sonnet-4-6", Version: "2.1.44", DaysAgo: 3,
			Events: []spanley.IngestEventInput{
				{EventKey: "off:0", Sequence: 1, EventType: "user_message", Role: "user", ContentPreview: "Ensure Stripe webhook handler deduplicates event IDs atomically in Postgres.", SourceOffset: 0, OccurredAt: ts(3, 120), RawPayload: mkRaw(map[string]any{"type": "user"})},
				{EventKey: "off:610", Sequence: 2, EventType: "tool_use", Role: "assistant", Model: "claude-sonnet-4-6", ToolName: "Edit", ContentPreview: "Added INSERT ... ON CONFLICT (stripe_event_id) DO NOTHING guard in handlers/webhooks/stripe.go", InputTokens: 15200, OutputTokens: 1380, CacheReadTokens: 11200, SourceOffset: 610, OccurredAt: ts(3, 117), RawPayload: mkRaw(map[string]any{"type": "assistant", "tool": "Edit"})},
				{EventKey: "off:2900", Sequence: 3, EventType: "assistant_message", Role: "assistant", Model: "claude-sonnet-4-6", ContentPreview: "Webhook deduplication is live with concurrent replay tests passing.", InputTokens: 17900, OutputTokens: 420, CacheReadTokens: 14600, SourceOffset: 2900, OccurredAt: ts(3, 115), RawPayload: mkRaw(map[string]any{"type": "assistant"})},
			},
		},
		{
			DeviceIdx: 1, Agent: models.AgentCodex, ExtID: "codex-88f4c102-33d1-7aa2-bb11",
			Title:   "Optimize Docker multi-stage build cache for Go microservices",
			Source:  "/Users/maya/.codex/sessions/2026/12/10/rollout-2026-12-10T11-12-00-88f4c102.jsonl",
			Workdir: "/Users/maya/code/infra-terraform", Project: "infra-terraform", Repo: "acme/infra-terraform", Branch: "perf/docker-buildkit",
			Model: "gpt-5.3-codex", Version: "0.91.1", DaysAgo: 4,
			Events: []spanley.IngestEventInput{
				{EventKey: "ord:0", Sequence: 1, EventType: "user_message", Role: "user", ContentPreview: "Cut CI container build times from 4m down to <45s using BuildKit cache mounts.", SourceOffset: 0, OccurredAt: ts(4, 300), RawPayload: mkRaw(map[string]any{"type": "message", "role": "user"})},
				{EventKey: "ord:1", Sequence: 2, EventType: "tool_use", Role: "assistant", Model: "gpt-5.3-codex", ToolName: "shell", ContentPreview: "Added --mount=type=cache,target=/root/.cache/go-build and /go/pkg/mod across 6 Dockerfiles.", InputTokens: 19400, OutputTokens: 1190, CacheReadTokens: 12100, SourceOffset: 880, OccurredAt: ts(4, 294), RawPayload: mkRaw(map[string]any{"type": "function_call", "name": "shell"})},
				{EventKey: "ord:2", Sequence: 3, EventType: "assistant_message", Role: "assistant", Model: "gpt-5.3-codex", ContentPreview: "Build times dropped from 4m12s to 34s on warm cache!", InputTokens: 20800, OutputTokens: 390, CacheReadTokens: 16200, SourceOffset: 2450, OccurredAt: ts(4, 290), RawPayload: mkRaw(map[string]any{"type": "message", "role": "assistant"})},
			},
		},
		{
			DeviceIdx: 2, Agent: models.AgentAntigravity, ExtID: "ag-44c912ab-9d01-41ee-8122",
			Title:   "Migrate web frontend design system to Tailwind v4 + dark shadcn/ui",
			Source:  "/home/liam/.gemini/antigravity-cli/brain/44c912ab-9d01-41ee-8122/.system_generated/logs/transcript.jsonl",
			Workdir: "/home/liam/src/customer-portal", Project: "customer-portal", Repo: "acme/customer-portal", Branch: "feat/dark-ui-refresh",
			Model: "gemini-3-pro", Version: "2.4.0", DaysAgo: 5,
			Events: []spanley.IngestEventInput{
				{EventKey: "step:0", Sequence: 1, EventType: "user_message", Role: "user", ContentPreview: "Upgrade customer-portal from Tailwind v3 to v4 and standardize dark mode tokens.", SourceOffset: 0, OccurredAt: ts(5, 200), RawPayload: mkRaw(map[string]any{"type": "USER_INPUT"})},
				{EventKey: "step:1", Sequence: 2, EventType: "tool_use", Role: "assistant", Model: "gemini-3-pro", ToolName: "edit_file", ContentPreview: "Migrated theme tokens to @theme inline in app.css and verified Vite production bundle.", InputTokens: 26700, OutputTokens: 2110, CacheReadTokens: 18400, SourceOffset: 1120, OccurredAt: ts(5, 194), RawPayload: mkRaw(map[string]any{"type": "PLANNER_RESPONSE", "tool": "edit_file"})},
				{EventKey: "step:2", Sequence: 3, EventType: "assistant_message", Role: "assistant", Model: "gemini-3-pro", ContentPreview: "Tailwind v4 migration complete with zero TypeScript or lint errors.", InputTokens: 28100, OutputTokens: 510, CacheReadTokens: 24900, SourceOffset: 3820, OccurredAt: ts(5, 190), RawPayload: mkRaw(map[string]any{"type": "PLANNER_RESPONSE"})},
			},
		},
		{
			DeviceIdx: 3, Agent: models.AgentOpenCode, ExtID: "oc-ses_01k9u2r8k1v4b8z9",
			Title:   "Benchmark vLLM FP8 KV-cache throughput on H100 cluster",
			Source:  "/home/priya/.local/share/opencode/opencode.db#session:oc-ses_01k9u2r8k1v4b8z9",
			Workdir: "/home/priya/ml/agent-evals", Project: "agent-evals", Repo: "acme/agent-evals", Branch: "exp/fp8-kv-cache",
			Model: "claude-opus-4-6", Version: "1.4.8", DaysAgo: 7,
			Events: []spanley.IngestEventInput{
				{EventKey: "msg:1", Sequence: 1, EventType: "user_message", Role: "user", ContentPreview: "Write a reproducible throughput sweep comparing bf16 vs fp8 KV cache at 32k context.", SourceOffset: 1, OccurredAt: ts(7, 100), RawPayload: mkRaw(map[string]any{"role": "user"})},
				{EventKey: "msg:2", Sequence: 2, EventType: "tool_use", Role: "assistant", Model: "claude-opus-4-6", ToolName: "bash", ContentPreview: "Ran sweep: FP8 KV-cache increased max concurrency by 1.85x with <0.3% eval delta.", InputTokens: 29400, OutputTokens: 1940, CacheReadTokens: 21000, SourceOffset: 2, OccurredAt: ts(7, 94), RawPayload: mkRaw(map[string]any{"tool": "bash"})},
				{EventKey: "msg:3", Sequence: 3, EventType: "assistant_message", Role: "assistant", Model: "claude-opus-4-6", ContentPreview: "Results saved to benchmarks/fp8-kv-report.json — recommending FP8 KV cache for staging.", InputTokens: 31200, OutputTokens: 690, CacheReadTokens: 27400, SourceOffset: 3, OccurredAt: ts(7, 90), RawPayload: mkRaw(map[string]any{"role": "assistant"})},
			},
		},
	}

	for _, ss := range sessionsToSeed {
		dev := devices[ss.DeviceIdx]
		_, err := spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, org, dev, spanley.IngestBatchRequest{
			Sessions: []spanley.IngestSessionInput{
				{
					AgentType:         ss.Agent,
					ExternalSessionID: ss.ExtID,
					Title:             ss.Title,
					SourcePath:        ss.Source,
					WorkingDirectory:  ss.Workdir,
					ProjectName:       ss.Project,
					GitRepo:           ss.Repo,
					GitBranch:         ss.Branch,
					ModelName:         ss.Model,
					AgentVersion:      ss.Version,
					Status:            "completed",
					StartedAt:         ss.Events[0].OccurredAt,
					LastActivityAt:    ss.Events[len(ss.Events)-1].OccurredAt,
					Events:            ss.Events,
				},
			},
		})
		if err != nil {
			return fmt.Errorf("seed session %s: %w", ss.ExtID, err)
		}
	}

	fleetDevices, fleetProjects, err := seedFleet(ctx, org, []*models.Team{&platformTeam, &productTeam, &aiTeam}, pwHash, enrTok.ID, now)
	if err != nil {
		return err
	}
	historyProjects := append([][]string{
		{"billing-api", "auth-service"},
		{"infra-terraform", "realtime-hub"},
		{"customer-portal", "realtime-hub"},
		{"agent-evals", "data-pipeline"},
		{"billing-api", "auth-service"},
	}, fleetProjects...)
	generated, err := seedHistory(ctx, store, org, append(devices, fleetDevices...), historyProjects, now)
	if err != nil {
		return err
	}

	// Add a completed sample device command for auditability.
	exitZero := 0
	cmdOut := "Spanley Daemon v0.1.0\nHost: alex-mbp.local (darwin/arm64)\nDiscovered sources: claude_code=18, claude_cowork=3, antigravity=12, codex=9, opencode=1\nQueue backlog: 0 bytes"
	doneAt := now.Add(-10 * time.Minute)
	_ = model.Create(ctx, &models.DeviceCommand{
		OrganizationID: org.ID,
		DeviceID:       devices[0].ID,
		IssuedByUserID: &admin.ID,
		CommandType:    "diagnostics",
		Payload:        db.NewJSON(map[string]any{}),
		RequiredScope:  models.ScopeCommandExec,
		Status:         "completed",
		Output:         &cmdOut,
		ExitCode:       &exitZero,
		DispatchedAt:   &doneAt,
		CompletedAt:    &doneAt,
	})

	spanley.RecordAudit(ctx, org.ID, &admin.ID, nil, "organization.seeded", "organization", fmt.Sprintf("%d", org.ID), map[string]any{
		"sessions": len(sessionsToSeed) + generated,
		"devices":  len(devices) + len(fleetDevices),
	}, "127.0.0.1")

	return nil
}
