import { router, useForm } from '@inertiajs/react';
import { HardDrive, RefreshCw, ScrollText } from 'lucide-react';
import * as React from 'react';
import { EmptyState } from '@/components/EmptyState';
import { SummarySettingsCard } from '@/components/settings/SummarySettingsCard';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
    Card,
    CardAction,
    CardContent,
    CardDescription,
    CardFooter,
    CardHeader,
    CardTitle,
} from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect } from '@/components/ui/native-select';
import { Switch } from '@/components/ui/switch';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import AppLayout from '@/layouts/AppLayout';
import { cn, formatBytes, formatNumber, formatRelativeTime } from '@/lib/utils';
import type { AuditLog, GoogleWorkspaceConnection, Organization, SummarySettings } from '@/types';

interface SettingsIndexProps {
    organization: Organization;
    canManage: boolean;
    multiTenant: boolean;
    googleWorkspace: GoogleWorkspaceConnection | null;
    googleOAuth: boolean;
    storageStats: {
        storage_driver: string;
        event_count: number;
        raw_bytes: number;
    }[];
    pendingOffload: number;
    s3Config: {
        configured: boolean;
        bucket: string;
        region: string;
        endpoint: string;
    };
    auditLogs: AuditLog[];
    summaries: SummarySettings;
}

type SettingsTab = 'general' | 'summaries' | 'storage' | 'google' | 'audit';

const STORAGE_DRIVERS: {
    id: 'database' | 's3';
    title: string;
    description: string;
}[] = [
    {
        id: 'database',
        title: 'PostgreSQL',
        description: 'Store raw payloads inline in trace_events. No extra infrastructure.',
    },
    {
        id: 's3',
        title: 'S3-compatible object storage',
        description: 'Store raw payloads in S3, R2 or MinIO and keep object keys in PostgreSQL.',
    },
];

const driverLabel = (driver: string) => STORAGE_DRIVERS.find((d) => d.id === driver)?.title ?? driver;

function Field({
    label,
    htmlFor,
    hint,
    children,
}: {
    label: string;
    htmlFor: string;
    hint?: string;
    children: React.ReactNode;
}) {
    return (
        <div className="grid content-start gap-2">
            <Label htmlFor={htmlFor}>{label}</Label>
            {children}
            {hint && <p className="text-sm text-muted-foreground">{hint}</p>}
        </div>
    );
}

function ToggleRow({
    id,
    title,
    description,
    checked,
    onCheckedChange,
    disabled,
}: {
    id: string;
    title: string;
    description: React.ReactNode;
    checked: boolean;
    onCheckedChange: (value: boolean) => void;
    disabled?: boolean;
}) {
    return (
        <div className="flex items-center justify-between gap-4 py-4 first:pt-0 last:pb-0">
            <div className="grid gap-1">
                <Label htmlFor={id}>{title}</Label>
                <p className="text-sm text-muted-foreground">{description}</p>
            </div>
            <Switch id={id} checked={checked} onCheckedChange={onCheckedChange} disabled={disabled} />
        </div>
    );
}

export default function SettingsIndex({
    organization,
    canManage,
    multiTenant,
    googleWorkspace,
    googleOAuth,
    storageStats,
    pendingOffload,
    s3Config,
    auditLogs,
    summaries,
}: SettingsIndexProps) {
    const [tab, setTab] = React.useState<SettingsTab>('general');
    const [syncAccessToken, setSyncAccessToken] = React.useState('');

    const generalForm = useForm({
        name: organization.name,
        domain: organization.domain || '',
        retention_days: organization.retention_days || 90,
        auto_join_by_domain: organization.settings?.auto_join_by_domain ?? false,
        default_sync_interval_seconds: organization.settings?.default_sync_interval_seconds ?? 15,
        redact_secrets: organization.settings?.redact_secrets ?? true,
        allow_remote_commands: organization.settings?.allow_remote_commands ?? true,
        allowed_agents: organization.settings?.allowed_agents ?? [
            'claude_code',
            'claude_cowork',
            'antigravity',
            'codex',
            'opencode',
        ],
    });

    const googleForm = useForm({
        domain: googleWorkspace?.domain || organization.domain || '',
        client_id: googleWorkspace?.client_id || '',
        client_secret: '',
        admin_email: googleWorkspace?.admin_email || '',
        service_account_json: '',
        auto_provision_users: googleWorkspace?.auto_provision_users ?? true,
        auto_sync_groups: googleWorkspace?.auto_sync_groups ?? true,
        default_role: googleWorkspace?.default_role || 'member',
    });

    const saveGeneral = (e: React.FormEvent) => {
        e.preventDefault();
        generalForm.patch('/settings/general');
    };

    const setStorageDriver = (driver: 'database' | 's3') => {
        router.patch('/settings/storage', { trace_storage_driver: driver });
    };

    const migrateToS3 = () => {
        router.post('/settings/storage/migrate-s3');
    };

    const saveGoogle = (e: React.FormEvent) => {
        e.preventDefault();
        googleForm.post('/settings/google-workspace', {
            onSuccess: () => googleForm.reset('service_account_json', 'client_secret'),
        });
    };

    const triggerGoogleSync = (demoMode: boolean) => {
        router.post(
            '/settings/google-workspace/sync',
            {
                access_token: syncAccessToken,
                demo_mode: demoMode,
            },
            { onFinish: () => setSyncAccessToken('') },
        );
    };

    const saveFooter = (processing: boolean) =>
        canManage ? (
            <CardFooter className="justify-end border-t">
                <Button type="submit" size="sm" disabled={processing}>
                    Save
                </Button>
            </CardFooter>
        ) : null;

    return (
        <AppLayout
            title="Settings"
            subtitle={`Manage ${organization.name}. ${multiTenant ? 'Multi-tenant mode.' : 'Self-hosted mode.'}`}
        >
            <Tabs value={tab} onValueChange={(v) => setTab(v as SettingsTab)}>
                <TabsList>
                    <TabsTrigger value="general">General</TabsTrigger>
                    <TabsTrigger value="summaries">AI summaries</TabsTrigger>
                    <TabsTrigger value="storage">Storage</TabsTrigger>
                    <TabsTrigger value="google">Google Workspace</TabsTrigger>
                    <TabsTrigger value="audit">
                        Audit log
                        <span className="text-muted-foreground tabular-nums">{auditLogs.length}</span>
                    </TabsTrigger>
                </TabsList>

                <TabsContent value="general">
                    <form onSubmit={saveGeneral} className="grid max-w-3xl gap-4">
                        <Card>
                            <CardHeader>
                                <CardTitle>Organization</CardTitle>
                                <CardDescription>Profile and defaults for newly enrolled devices.</CardDescription>
                            </CardHeader>
                            <CardContent className="grid gap-6 sm:grid-cols-2">
                                <Field label="Name" htmlFor="org-name">
                                    <Input
                                        id="org-name"
                                        value={generalForm.data.name}
                                        onChange={(e) => generalForm.setData('name', e.target.value)}
                                        disabled={!canManage}
                                    />
                                </Field>
                                <Field label="Domain" htmlFor="org-domain" hint="Your verified company domain.">
                                    <Input
                                        id="org-domain"
                                        value={generalForm.data.domain}
                                        onChange={(e) => generalForm.setData('domain', e.target.value)}
                                        placeholder="acme.dev"
                                        disabled={!canManage}
                                    />
                                </Field>
                                <Field
                                    label="Retention (days)"
                                    htmlFor="org-retention"
                                    hint="Delete entire sessions after 7 to 3650 days of inactivity."
                                >
                                    <Input
                                        id="org-retention"
                                        type="number"
                                        min={7}
                                        max={3650}
                                        className="tabular-nums"
                                        value={generalForm.data.retention_days}
                                        onChange={(e) => generalForm.setData('retention_days', Number(e.target.value))}
                                        disabled={!canManage}
                                    />
                                </Field>
                                <Field
                                    label="Sync interval (seconds)"
                                    htmlFor="org-sync-interval"
                                    hint="Default daemon upload interval."
                                >
                                    <Input
                                        id="org-sync-interval"
                                        type="number"
                                        min={5}
                                        max={3600}
                                        className="tabular-nums"
                                        value={generalForm.data.default_sync_interval_seconds}
                                        onChange={(e) =>
                                            generalForm.setData('default_sync_interval_seconds', Number(e.target.value))
                                        }
                                        disabled={!canManage}
                                    />
                                </Field>
                            </CardContent>
                            {saveFooter(generalForm.processing)}
                        </Card>

                        <Card>
                            <CardHeader>
                                <CardTitle>Policies</CardTitle>
                                <CardDescription>Access, redaction and remote command defaults.</CardDescription>
                            </CardHeader>
                            <CardContent className="divide-y">
                                <ToggleRow
                                    id="auto-join"
                                    title="Auto-join by domain"
                                    description="Add new Google users on a domain verified by the server operator."
                                    checked={generalForm.data.auto_join_by_domain}
                                    onCheckedChange={(v) => generalForm.setData('auto_join_by_domain', v)}
                                    disabled={!canManage}
                                />
                                {generalForm.errors.domain && (
                                    <p className="text-destructive text-sm">{generalForm.errors.domain}</p>
                                )}
                                <ToggleRow
                                    id="redact-secrets"
                                    title="Redact secrets"
                                    description="Strip tokens, keys and credentials on the device before upload."
                                    checked={generalForm.data.redact_secrets}
                                    onCheckedChange={(v) => generalForm.setData('redact_secrets', v)}
                                    disabled={!canManage}
                                />
                                <ToggleRow
                                    id="remote-commands"
                                    title="Allow remote commands"
                                    description={
                                        <>
                                            Audited diagnostics and force-sync for devices with{' '}
                                            <code className="font-mono text-xs">command:exec</code>.
                                        </>
                                    }
                                    checked={generalForm.data.allow_remote_commands}
                                    onCheckedChange={(v) => generalForm.setData('allow_remote_commands', v)}
                                    disabled={!canManage}
                                />
                            </CardContent>
                            {saveFooter(generalForm.processing)}
                        </Card>
                    </form>
                </TabsContent>

                <TabsContent value="summaries">
                    <SummarySettingsCard summaries={summaries} canManage={canManage} />
                </TabsContent>

                <TabsContent value="storage">
                    <div className="grid max-w-3xl gap-4">
                        <Card>
                            <CardHeader>
                                <CardTitle>Trace storage</CardTitle>
                                <CardDescription>
                                    New S3 payloads stay in PostgreSQL until the background worker uploads them.
                                </CardDescription>
                            </CardHeader>
                            <CardContent className="grid gap-3">
                                {STORAGE_DRIVERS.map((driver) => {
                                    const active = organization.trace_storage_driver === driver.id;
                                    return (
                                        <button
                                            key={driver.id}
                                            type="button"
                                            disabled={!canManage}
                                            aria-pressed={active}
                                            onClick={() => canManage && setStorageDriver(driver.id)}
                                            className={cn(
                                                'flex items-start justify-between gap-4 rounded-lg border p-4 text-left transition-colors disabled:cursor-not-allowed',
                                                active ? 'border-ring bg-muted/40' : 'enabled:hover:bg-muted/40',
                                            )}
                                        >
                                            <div className="grid gap-1">
                                                <span className="text-sm font-medium">{driver.title}</span>
                                                <span className="text-sm text-muted-foreground">
                                                    {driver.description}
                                                </span>
                                            </div>
                                            {active && <Badge variant="success">Active</Badge>}
                                        </button>
                                    );
                                })}
                            </CardContent>
                        </Card>

                        <Card className="gap-0 pb-0">
                            <CardHeader className="border-b pb-6">
                                <CardTitle>Storage usage</CardTitle>
                                <CardDescription>
                                    {s3Config.configured ? (
                                        <>
                                            Connected to bucket{' '}
                                            <span className="font-mono text-xs">{s3Config.bucket}</span> (
                                            {s3Config.region}).
                                        </>
                                    ) : (
                                        <>
                                            S3 is not configured (<span className="font-mono text-xs">AWS_BUCKET</span>
                                            ). Production requires a bucket. Local development can use the private disk.
                                        </>
                                    )}
                                </CardDescription>
                                <CardAction>
                                    <Badge variant={s3Config.configured ? 'success' : 'muted'}>
                                        {s3Config.configured ? 'S3 connected' : 'S3 not configured'}
                                    </Badge>
                                </CardAction>
                            </CardHeader>
                            {storageStats.length === 0 ? (
                                <EmptyState
                                    icon={HardDrive}
                                    title="No stored events"
                                    description="Usage appears once traces are ingested."
                                />
                            ) : (
                                <Table>
                                    <TableHeader>
                                        <TableRow className="hover:bg-transparent">
                                            <TableHead>Driver</TableHead>
                                            <TableHead className="text-right">Events</TableHead>
                                            <TableHead className="text-right">Raw size</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {storageStats.map((st) => (
                                            <TableRow key={st.storage_driver}>
                                                <TableCell className="font-medium">
                                                    {driverLabel(st.storage_driver)}
                                                </TableCell>
                                                <TableCell className="text-right tabular-nums">
                                                    {formatNumber(st.event_count)}
                                                </TableCell>
                                                <TableCell className="text-right tabular-nums">
                                                    {formatBytes(st.raw_bytes)}
                                                </TableCell>
                                            </TableRow>
                                        ))}
                                    </TableBody>
                                </Table>
                            )}
                            {canManage && (
                                <CardFooter className="justify-between gap-4 border-t py-6">
                                    <p className="text-sm text-muted-foreground">
                                        {pendingOffload > 0
                                            ? `${formatNumber(pendingOffload)} payloads queued for background offload to object storage.`
                                            : 'Queue existing PostgreSQL payloads for background offload to object storage.'}
                                    </p>
                                    <Button variant="outline" size="sm" onClick={migrateToS3}>
                                        Offload to object storage
                                    </Button>
                                </CardFooter>
                            )}
                        </Card>
                    </div>
                </TabsContent>

                <TabsContent value="google">
                    <div className="grid items-start gap-4 lg:grid-cols-3">
                        <form onSubmit={saveGoogle} className="lg:col-span-2">
                            <Card>
                                <CardHeader>
                                    <CardTitle>Google Workspace</CardTitle>
                                    <CardDescription>Import your directory and Google Groups as teams.</CardDescription>
                                    <CardAction>
                                        <Badge variant={googleOAuth ? 'success' : 'muted'}>
                                            {googleOAuth ? 'SSO enabled' : 'SSO not configured'}
                                        </Badge>
                                    </CardAction>
                                </CardHeader>
                                <CardContent className="grid gap-6">
                                    <div className="grid gap-6 sm:grid-cols-2">
                                        <Field label="Domain" htmlFor="gw-domain">
                                            <Input
                                                id="gw-domain"
                                                value={googleForm.data.domain}
                                                onChange={(e) => googleForm.setData('domain', e.target.value)}
                                                placeholder="acme.dev"
                                                required
                                            />
                                        </Field>
                                        <Field label="Admin email" htmlFor="gw-admin-email">
                                            <Input
                                                id="gw-admin-email"
                                                type="email"
                                                value={googleForm.data.admin_email}
                                                onChange={(e) => googleForm.setData('admin_email', e.target.value)}
                                                placeholder="it-admin@acme.dev"
                                            />
                                        </Field>
                                        <Field label="OAuth client ID" htmlFor="gw-client-id" hint="Optional.">
                                            <Input
                                                id="gw-client-id"
                                                className="font-mono text-xs"
                                                value={googleForm.data.client_id}
                                                onChange={(e) => googleForm.setData('client_id', e.target.value)}
                                                placeholder="123456.apps.googleusercontent.com"
                                            />
                                        </Field>
                                        <Field
                                            label="Default role"
                                            htmlFor="gw-default-role"
                                            hint="Role for provisioned users."
                                        >
                                            <NativeSelect
                                                id="gw-default-role"
                                                className="w-full"
                                                value={googleForm.data.default_role}
                                                onChange={(e) => googleForm.setData('default_role', e.target.value)}
                                            >
                                                <option value="member">Member</option>
                                                <option value="viewer">Viewer</option>
                                                <option value="admin">Admin</option>
                                            </NativeSelect>
                                        </Field>
                                    </div>

                                    <Field
                                        label="Service account JSON"
                                        htmlFor="gw-service-account"
                                        hint="Optional. Stored encrypted. Live sync uses the Admin SDK token below."
                                    >
                                        <Textarea
                                            id="gw-service-account"
                                            value={googleForm.data.service_account_json}
                                            onChange={(e) => googleForm.setData('service_account_json', e.target.value)}
                                            placeholder='{"type":"service_account","project_id":"..."}'
                                            className="min-h-24 font-mono text-xs"
                                        />
                                    </Field>

                                    <div className="divide-y rounded-lg border px-4 py-4">
                                        <ToggleRow
                                            id="gw-auto-provision"
                                            title="Auto-provision users"
                                            description="Create accounts for directory users automatically."
                                            checked={googleForm.data.auto_provision_users}
                                            onCheckedChange={(v) => googleForm.setData('auto_provision_users', v)}
                                        />
                                        <ToggleRow
                                            id="gw-sync-groups"
                                            title="Sync groups as teams"
                                            description="Mirror Google Groups into Spanley teams."
                                            checked={googleForm.data.auto_sync_groups}
                                            onCheckedChange={(v) => googleForm.setData('auto_sync_groups', v)}
                                        />
                                    </div>
                                </CardContent>
                                {saveFooter(googleForm.processing)}
                            </Card>
                        </form>

                        <Card>
                            <CardHeader>
                                <CardTitle>Directory sync</CardTitle>
                                <CardDescription>
                                    Preview leaves users and teams unchanged. Live sync requires an Admin SDK token.
                                </CardDescription>
                            </CardHeader>
                            <CardContent className="grid gap-6">
                                <Field
                                    label="Admin SDK token"
                                    htmlFor="gw-sync-token"
                                    hint="Optional. Required for a live sync."
                                >
                                    <Input
                                        id="gw-sync-token"
                                        type="password"
                                        className="font-mono text-xs"
                                        value={syncAccessToken}
                                        onChange={(e) => setSyncAccessToken(e.target.value)}
                                        placeholder="ya29.a0..."
                                    />
                                </Field>

                                {googleWorkspace?.last_sync_summary && (
                                    <dl className="grid gap-2 rounded-lg border bg-muted/40 p-4 text-sm">
                                        <div className="flex items-center justify-between gap-4">
                                            <dt className="text-muted-foreground">Last sync</dt>
                                            <dd>{formatRelativeTime(googleWorkspace.last_synced_at)}</dd>
                                        </div>
                                        <div className="flex items-center justify-between gap-4">
                                            <dt className="text-muted-foreground">Users imported</dt>
                                            <dd className="tabular-nums">
                                                {formatNumber(googleWorkspace.last_sync_summary.users_imported)}
                                            </dd>
                                        </div>
                                        <div className="flex items-center justify-between gap-4">
                                            <dt className="text-muted-foreground">Groups imported</dt>
                                            <dd className="tabular-nums">
                                                {formatNumber(googleWorkspace.last_sync_summary.groups_imported)}
                                            </dd>
                                        </div>
                                        <div className="flex items-center justify-between gap-4">
                                            <dt className="text-muted-foreground">Mode</dt>
                                            <dd>{googleWorkspace.last_sync_summary.mode}</dd>
                                        </div>
                                    </dl>
                                )}
                            </CardContent>
                            <CardFooter className="justify-end border-t">
                                <Button
                                    type="button"
                                    size="sm"
                                    disabled={!canManage || !googleWorkspace}
                                    onClick={() => triggerGoogleSync(syncAccessToken.trim() === '')}
                                >
                                    <RefreshCw />
                                    {syncAccessToken.trim() ? 'Run live sync' : 'Run preview sync'}
                                </Button>
                            </CardFooter>
                        </Card>
                    </div>
                </TabsContent>

                <TabsContent value="audit">
                    <Card className="gap-0 pb-0">
                        <CardHeader className="border-b pb-6">
                            <CardTitle>Audit log</CardTitle>
                            <CardDescription>
                                Enrollments, revocations, exports, syncs and remote commands.
                            </CardDescription>
                        </CardHeader>
                        {auditLogs.length === 0 ? (
                            <EmptyState
                                icon={ScrollText}
                                title="No audit events"
                                description="Activity will appear here."
                            />
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow className="hover:bg-transparent">
                                        <TableHead>Action</TableHead>
                                        <TableHead>Target</TableHead>
                                        <TableHead>Metadata</TableHead>
                                        <TableHead>IP address</TableHead>
                                        <TableHead className="text-right">Time</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {auditLogs.map((log) => (
                                        <TableRow key={log.id}>
                                            <TableCell>
                                                <Badge variant="secondary" className="font-mono">
                                                    {log.action}
                                                </Badge>
                                            </TableCell>
                                            <TableCell className="font-mono text-xs">
                                                {log.target_type ? `${log.target_type}#${log.target_id}` : '—'}
                                            </TableCell>
                                            <TableCell className="max-w-md truncate font-mono text-xs text-muted-foreground">
                                                {JSON.stringify(log.metadata)}
                                            </TableCell>
                                            <TableCell className="font-mono text-xs text-muted-foreground">
                                                {log.ip_address || '—'}
                                            </TableCell>
                                            <TableCell className="text-right text-muted-foreground">
                                                {formatRelativeTime(log.created_at)}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </Card>
                </TabsContent>
            </Tabs>
        </AppLayout>
    );
}
