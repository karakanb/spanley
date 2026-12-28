package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_15_000001_create_organizations_and_teams_tables", Run: createOrganizationsAndTeamsTables},
	{Name: "2026_12_15_000002_create_devices_and_auth_tables", Run: createDevicesAndAuthTables},
	{Name: "2026_12_15_000003_create_traces_and_audit_tables", Run: createTracesAndAuditTables},
	{Name: "2026_12_15_000004_add_cost_usd_to_trace_events", Run: addCostUSDToTraceEvents},
	{Name: "2026_12_16_000001_add_tool_calls_and_daily_rollups", Run: addToolCallsAndDailyRollups},
	{Name: "2026_12_16_000002_harden_trace_collection", Run: hardenTraceCollection},
	{Name: "2026_12_17_000001_scope_sessions_to_device", Run: scopeSessionsToDevice},
	{Name: "2026_12_22_000001_add_login_disabled_to_organization_members", Run: addLoginDisabledToOrganizationMembers},
	{Name: "2026_12_29_000001_add_two_factor_and_api_tokens", Run: addTwoFactorAndAPITokens},
	{Name: "2026_12_29_000002_add_session_summaries", Run: addSessionSummaries},
}
