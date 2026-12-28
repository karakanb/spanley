export interface User {
    id: number;
    name: string;
    email: string;
    avatar_url: string | null;
    provider: string | null;
    created_at: string;
}

export interface OrgSettings {
    default_sync_interval_seconds: number;
    redact_secrets: boolean;
    allow_remote_commands: boolean;
    allowed_agents: string[];
    custom_redaction_patterns?: string[];
    auto_join_by_domain: boolean;
}

export interface Organization {
    id: number;
    name: string;
    slug: string;
    domain: string | null;
    plan: string;
    trace_storage_driver: 'database' | 's3';
    retention_days: number;
    settings: OrgSettings;
    created_at: string;
}

export interface OrgMembership {
    organization: Organization;
    role: string;
}

export interface AuthState {
    user: User | null;
    organization: Organization | null;
    role: string;
    organizations: OrgMembership[];
}

export interface SharedPageProps {
    [key: string]: unknown;
    appName: string;
    multiTenant: boolean;
    status?: string | null;
    auth: AuthState;
}

export interface DeviceRemoteConfig {
    sync_interval_seconds: number;
    redact_secrets: boolean;
    allow_remote_commands: boolean;
    paused: boolean;
}

export interface Device {
    id: number;
    organization_id: number;
    user_id: number | null;
    name: string;
    hostname: string;
    os: string;
    arch: string;
    os_username: string;
    git_email: string | null;
    daemon_version: string;
    token_prefix: string;
    scopes: string[];
    status: 'active' | 'paused' | 'revoked';
    watched_agents: string[];
    remote_config: DeviceRemoteConfig;
    last_seen_at: string | null;
    last_ip: string | null;
    total_sessions: number;
    total_events: number;
    total_bytes: number;
    created_at: string;
    user?: User;
}

export interface EnrollmentToken {
    id: number;
    name: string;
    token_prefix: string;
    scopes: string[];
    max_uses: number | null;
    uses_count: number;
    expires_at: string | null;
    revoked_at: string | null;
    created_at: string;
}

export interface DeviceCommand {
    id: number;
    device_id: number;
    command_type: string;
    status: 'pending' | 'dispatched' | 'completed' | 'failed' | 'expired';
    output: string | null;
    exit_code: number | null;
    dispatched_at: string | null;
    completed_at: string | null;
    created_at: string;
}

export interface Team {
    id: number;
    name: string;
    slug: string;
    description: string | null;
    external_id: string | null;
    members?: { id: number; user_id: number; role: string }[];
}

export interface OrganizationMember {
    id: number;
    organization_id: number;
    user_id: number;
    role: 'owner' | 'admin' | 'member' | 'viewer';
    department: string | null;
    title: string | null;
    external_id: string | null;
    login_disabled: boolean;
    joined_at: string;
    user?: User;
}

export interface OrganizationInvitation {
    id: number;
    email: string;
    role: string;
    token: string;
    expires_at: string;
    accepted_at: string | null;
    created_at: string;
    organization?: Organization;
    team?: Team;
}

export interface APIToken {
    id: number;
    name: string;
    scopes: string[];
    organization: string;
    created_at: string;
    last_used_at: string | null;
    expires_at: string | null;
}

export interface SummarySettings {
    settings: {
        enabled: boolean;
        provider: string;
        model: string | null;
        daily_limit: number;
        backfill_days: number;
        last_error: string | null;
        last_error_at: string | null;
    };
    has_key: boolean;
    used_today: number;
    providers: string[];
}

export type SessionOutcome = 'completed' | 'partial' | 'failed' | 'unclear';

export interface TraceSession {
    id: number;
    organization_id: number;
    device_id: number | null;
    user_id: number | null;
    team_id: number | null;
    agent_type: string;
    external_session_id: string;
    title: string | null;
    source_path: string;
    working_directory: string | null;
    project_name: string | null;
    git_repo: string | null;
    git_branch: string | null;
    model_name: string | null;
    agent_version: string | null;
    status: string;
    event_count: number;
    turn_count: number;
    tool_call_count: number;
    input_tokens: number;
    output_tokens: number;
    cache_read_tokens: number;
    cache_write_tokens: number;
    estimated_cost_usd: string | number;
    raw_bytes: number;
    storage_driver: 'database' | 's3';
    storage_key: string | null;
    summary_title: string | null;
    summary: string | null;
    summary_outcome: SessionOutcome | null;
    summary_model: string | null;
    summarized_at: string | null;
    started_at: string;
    last_activity_at: string;
    user?: User;
    device?: Device;
    team?: Team;
}

export interface TraceEvent {
    id: number;
    sequence: number;
    event_key: string;
    event_type: string;
    role: string | null;
    model: string | null;
    tool_name: string | null;
    content_preview: string | null;
    input_tokens: number;
    output_tokens: number;
    cache_read_tokens: number;
    cache_write_tokens: number;
    raw_bytes: number;
    storage_driver: 'database' | 's3';
    storage_key: string | null;
    source_offset: number;
    occurred_at: string;
    resolved_payload?: unknown;
    /** Bookkeeping event sent without its payload; fetch `/sessions/{id}/events/{event}` to inspect it. */
    payload_omitted?: boolean;
    /** Long strings in the payload were shortened for display; the full payload is fetched on demand. */
    payload_clipped?: boolean;
}

export interface GoogleWorkspaceConnection {
    id: number;
    domain: string;
    client_id: string | null;
    admin_email: string | null;
    auto_provision_users: boolean;
    auto_sync_groups: boolean;
    default_role: string;
    sync_status: string;
    last_synced_at: string | null;
    last_sync_summary: {
        users_imported: number;
        users_updated: number;
        groups_imported: number;
        groups_updated: number;
        mode: string;
        warnings?: string[];
    } | null;
    last_error: string | null;
}

export interface AuditLog {
    id: number;
    action: string;
    target_type: string | null;
    target_id: string | null;
    metadata: Record<string, unknown>;
    ip_address: string | null;
    created_at: string;
}
