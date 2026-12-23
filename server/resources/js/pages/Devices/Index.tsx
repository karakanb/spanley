import { Link, router, useForm, usePage } from '@inertiajs/react';
import { KeyRound, Laptop, MoreHorizontal, Play, Plus, Settings2, Terminal, Trash2, UserRound } from 'lucide-react';
import * as React from 'react';
import { AgentLogo } from '@/components/AgentBadge';
import { CodeBlock } from '@/components/CopyButton';
import { EmptyState } from '@/components/EmptyState';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect } from '@/components/ui/native-select';
import { Switch } from '@/components/ui/switch';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import AppLayout from '@/layouts/AppLayout';
import { cn, formatBytes, formatNumber, formatRelativeTime, getAgentMeta, isDeviceOnline } from '@/lib/utils';
import type { Device, DeviceCommand, EnrollmentToken, SharedPageProps, Team } from '@/types';

interface DevicesIndexProps {
    devices: Device[];
    assignees: { id: number; name: string; email: string }[];
    enrollmentTokens: EnrollmentToken[];
    recentCommands: DeviceCommand[];
    teams: Team[];
    canManage: boolean;
    appUrl: string;
    availableAgents: string[];
    availableScopes: string[];
}

type DevicesTab = 'fleet' | 'rollout' | 'commands';

const deviceStatusVariant = {
    active: 'success',
    paused: 'warning',
    revoked: 'destructive',
} as const;
const deviceStatusLabel = {
    active: 'Active',
    paused: 'Paused',
    revoked: 'Revoked',
} as const;

const commandStatusVariant = (status: DeviceCommand['status']) =>
    status === 'completed'
        ? 'success'
        : status === 'failed'
          ? 'destructive'
          : status === 'expired'
            ? 'muted'
            : 'warning';

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function ScopeBadges({ scopes }: { scopes: string[] }) {
    if (scopes.length === 0) return <span className="text-muted-foreground">—</span>;
    return (
        <div className="flex flex-wrap gap-1">
            {scopes.map((sc) => (
                <Badge key={sc} variant="muted" className="font-mono">
                    {sc}
                </Badge>
            ))}
        </div>
    );
}

function Step({
    n,
    title,
    description,
    children,
}: {
    n: number;
    title: string;
    description?: React.ReactNode;
    children?: React.ReactNode;
}) {
    return (
        <li className="grid min-w-0 grid-cols-[1.5rem_minmax(0,1fr)] gap-x-3">
            <span className="flex size-6 items-center justify-center rounded-full border bg-muted/40 text-xs font-medium tabular-nums text-muted-foreground">
                {n}
            </span>
            <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2 pt-0.5">
                <div>
                    <p className="text-sm font-medium">{title}</p>
                    {description && <p className="mt-0.5 text-sm text-muted-foreground">{description}</p>}
                </div>
                {children}
            </div>
        </li>
    );
}

export default function DevicesIndex({
    devices,
    enrollmentTokens,
    recentCommands,
    teams,
    assignees,
    canManage,
    appUrl,
    availableAgents,
    availableScopes,
}: DevicesIndexProps) {
    const page = usePage<SharedPageProps>();
    const flash = (page.flash ?? {}) as Record<string, unknown>;
    const createdToken = typeof flash.createdToken === 'string' ? flash.createdToken : null;

    const [activeTab, setActiveTab] = React.useState<DevicesTab>('fleet');
    const [editingDevice, setEditingDevice] = React.useState<Device | null>(null);
    const [commandDevice, setCommandDevice] = React.useState<Device | null>(null);
    const [assigningDevice, setAssigningDevice] = React.useState<Device | null>(null);
    const [tokenModalOpen, setTokenModalOpen] = React.useState(false);
    const [revealOpen, setRevealOpen] = React.useState(createdToken !== null);

    const [editName, setEditName] = React.useState('');
    const [editStatus, setEditStatus] = React.useState<'active' | 'paused' | 'revoked'>('active');
    const [editInterval, setEditInterval] = React.useState(15);
    const [editRedact, setEditRedact] = React.useState(true);
    const [editRemoteCmds, setEditRemoteCmds] = React.useState(true);
    const [editAgents, setEditAgents] = React.useState<string[]>([]);

    const [selectedCmdType, setSelectedCmdType] = React.useState('diagnostics');

    React.useEffect(() => {
        if (createdToken) setRevealOpen(true);
    }, [createdToken]);

    const tokenForm = useForm({
        name: 'MDM Engineering Fleet',
        team_id: '' as string | number,
        scopes: availableScopes,
        max_uses: '' as string | number,
        expires_in_days: 90,
    });

    const assignForm = useForm({
        user_id: '',
        include_past_sessions: true,
    });

    const openAssign = (d: Device) => {
        const suggested = assignees.find((a) => a.email.toLowerCase() === d.git_email?.toLowerCase());
        assignForm.clearErrors();
        assignForm.setData({
            user_id: String(d.user_id ?? suggested?.id ?? ''),
            include_past_sessions: true,
        });
        setAssigningDevice(d);
    };

    const saveAssignment = (e: React.FormEvent) => {
        e.preventDefault();
        if (!assigningDevice) return;
        assignForm.transform((data) => ({
            ...data,
            user_id: data.user_id ? Number(data.user_id) : null,
        }));
        assignForm.patch(`/devices/${assigningDevice.id}/owner`, {
            preserveScroll: true,
            onSuccess: () => setAssigningDevice(null),
        });
    };

    const openEdit = (d: Device) => {
        setEditingDevice(d);
        setEditName(d.name);
        setEditStatus(d.status);
        setEditInterval(d.remote_config?.sync_interval_seconds ?? 15);
        setEditRedact(d.remote_config?.redact_secrets ?? true);
        setEditRemoteCmds(d.remote_config?.allow_remote_commands ?? true);
        setEditAgents(d.watched_agents ?? availableAgents);
    };

    const saveDevice = (e: React.FormEvent) => {
        e.preventDefault();
        if (!editingDevice) return;
        router.patch(
            `/devices/${editingDevice.id}`,
            {
                name: editName,
                status: editStatus,
                watched_agents: editAgents,
                sync_interval_seconds: editInterval,
                redact_secrets: editRedact,
                allow_remote_commands: editRemoteCmds,
                paused: editStatus === 'paused',
            },
            {
                onFinish: () => setEditingDevice(null),
            },
        );
    };

    const sendCommand = (e: React.FormEvent) => {
        e.preventDefault();
        if (!commandDevice) return;
        router.post(
            `/devices/${commandDevice.id}/commands`,
            { command_type: selectedCmdType },
            {
                onFinish: () => {
                    setCommandDevice(null);
                    setActiveTab('commands');
                },
            },
        );
    };

    const revokeDevice = (d: Device) => {
        if (window.confirm(`Revoke credentials for ${d.name} (${d.hostname})?`)) {
            router.delete(`/devices/${d.id}`);
        }
    };

    const createToken = (e: React.FormEvent) => {
        e.preventDefault();
        tokenForm.transform((data) => ({
            ...data,
            team_id: data.team_id ? Number(data.team_id) : null,
            max_uses: data.max_uses ? Number(data.max_uses) : null,
        }));
        tokenForm.post('/enrollment-tokens', {
            onSuccess: () => {
                setTokenModalOpen(false);
                setActiveTab('rollout');
            },
        });
    };

    const toggleAgent = (agent: string, checked: boolean) =>
        setEditAgents((prev) =>
            checked ? [...prev.filter((a) => a !== agent), agent] : prev.filter((a) => a !== agent),
        );

    const toggleScope = (sc: string, checked: boolean) =>
        tokenForm.setData(
            'scopes',
            checked
                ? [...tokenForm.data.scopes.filter((s) => s !== sc), sc]
                : tokenForm.data.scopes.filter((s) => s !== sc),
        );

    const singleCmdLogin = `spanley login --server ${appUrl}`;
    const oneLineEnroll = `spanley enroll --server ${appUrl} --token-stdin`;
    const jamfScript = 'deploy/mdm/jamf-enroll.sh';

    return (
        <AppLayout
            title="Devices"
            subtitle="Manage enrolled workstations, rollout, and remote commands."
            actions={
                canManage && (
                    <Button size="sm" onClick={() => setTokenModalOpen(true)}>
                        <Plus />
                        Create token
                    </Button>
                )
            }
        >
            <Tabs value={activeTab} onValueChange={(v) => setActiveTab(v as DevicesTab)}>
                <TabsList>
                    <TabsTrigger value="fleet">
                        Fleet
                        <span className="text-xs text-muted-foreground tabular-nums">{devices.length}</span>
                    </TabsTrigger>
                    <TabsTrigger value="rollout">Rollout</TabsTrigger>
                    <TabsTrigger value="commands">
                        Commands
                        <span className="text-xs text-muted-foreground tabular-nums">{recentCommands.length}</span>
                    </TabsTrigger>
                </TabsList>

                <TabsContent value="fleet">
                    <Card className="gap-0 pb-0">
                        <CardHeader className="border-b pb-6">
                            <CardTitle>Enrolled devices</CardTitle>
                            <CardDescription>Workstations running the Spanley daemon</CardDescription>
                        </CardHeader>
                        {devices.length === 0 ? (
                            <EmptyState
                                icon={Laptop}
                                title="No devices enrolled"
                                description="Follow the rollout steps to connect your first workstation."
                                action={
                                    <Button variant="outline" size="sm" onClick={() => setActiveTab('rollout')}>
                                        View rollout steps
                                    </Button>
                                }
                            />
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow className="hover:bg-transparent">
                                        <TableHead>Device</TableHead>
                                        <TableHead>User</TableHead>
                                        <TableHead>Scopes</TableHead>
                                        <TableHead>Status</TableHead>
                                        <TableHead>Version</TableHead>
                                        <TableHead className="text-right">Sessions</TableHead>
                                        <TableHead className="text-right">Last seen</TableHead>
                                        {canManage && (
                                            <TableHead className="w-12">
                                                <span className="sr-only">Actions</span>
                                            </TableHead>
                                        )}
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {devices.map((d) => {
                                        const online = isDeviceOnline(d.last_seen_at) && d.status === 'active';
                                        const agentCount = (d.watched_agents ?? []).length;
                                        return (
                                            <TableRow key={d.id}>
                                                <TableCell className="max-w-72">
                                                    <div className="flex items-center gap-2">
                                                        <span
                                                            aria-hidden
                                                            className={cn(
                                                                'size-1.5 shrink-0 rounded-full',
                                                                online ? 'bg-success' : 'bg-muted-foreground/40',
                                                            )}
                                                        />
                                                        <span className="truncate font-medium">{d.name}</span>
                                                    </div>
                                                    <div className="truncate pl-3.5 font-mono text-xs text-muted-foreground">
                                                        {d.hostname} · {d.os}/{d.arch}
                                                    </div>
                                                </TableCell>
                                                <TableCell>
                                                    <div className="flex items-center gap-2">
                                                        {d.user?.name || d.os_username || 'Unknown user'}
                                                        {!d.user && <Badge variant="muted">Unassigned</Badge>}
                                                    </div>
                                                    <div className="text-xs text-muted-foreground">
                                                        {d.user?.email || d.git_email || (
                                                            <span className="font-mono">{d.token_prefix}</span>
                                                        )}
                                                    </div>
                                                </TableCell>
                                                <TableCell>
                                                    <ScopeBadges scopes={d.scopes ?? []} />
                                                    <div className="mt-1 text-xs text-muted-foreground">
                                                        {agentCount} {agentCount === 1 ? 'agent' : 'agents'} watched
                                                    </div>
                                                </TableCell>
                                                <TableCell>
                                                    <Badge variant={deviceStatusVariant[d.status]}>
                                                        {deviceStatusLabel[d.status]}
                                                    </Badge>
                                                </TableCell>
                                                <TableCell className="font-mono text-xs tabular-nums">
                                                    v{d.daemon_version}
                                                </TableCell>
                                                <TableCell className="text-right">
                                                    <div className="tabular-nums">{formatNumber(d.total_sessions)}</div>
                                                    <div className="text-xs text-muted-foreground tabular-nums">
                                                        {formatNumber(d.total_events)} events ·{' '}
                                                        {formatBytes(d.total_bytes)}
                                                    </div>
                                                </TableCell>
                                                <TableCell className="text-right">
                                                    {online ? (
                                                        <span className="inline-flex items-center gap-1.5">
                                                            <span className="size-1.5 rounded-full bg-success" />
                                                            Online
                                                        </span>
                                                    ) : (
                                                        <span className="text-muted-foreground">
                                                            {formatRelativeTime(d.last_seen_at)}
                                                        </span>
                                                    )}
                                                </TableCell>
                                                {canManage && (
                                                    <TableCell className="text-right">
                                                        <DropdownMenu>
                                                            <DropdownMenuTrigger asChild>
                                                                <Button
                                                                    variant="ghost"
                                                                    size="icon-sm"
                                                                    className="text-muted-foreground"
                                                                    aria-label={`Actions for ${d.name}`}
                                                                >
                                                                    <MoreHorizontal />
                                                                </Button>
                                                            </DropdownMenuTrigger>
                                                            <DropdownMenuContent align="end" className="w-44">
                                                                <DropdownMenuItem
                                                                    disabled={d.status !== 'active'}
                                                                    onSelect={() => setCommandDevice(d)}
                                                                >
                                                                    <Play />
                                                                    Run command
                                                                </DropdownMenuItem>
                                                                <DropdownMenuItem
                                                                    disabled={d.status === 'revoked'}
                                                                    onSelect={() => openEdit(d)}
                                                                >
                                                                    <Settings2 />
                                                                    Configure
                                                                </DropdownMenuItem>
                                                                <DropdownMenuItem onSelect={() => openAssign(d)}>
                                                                    <UserRound />
                                                                    Assign to member
                                                                </DropdownMenuItem>
                                                                {d.status !== 'revoked' && (
                                                                    <>
                                                                        <DropdownMenuSeparator />
                                                                        <DropdownMenuItem
                                                                            variant="destructive"
                                                                            onSelect={() => revokeDevice(d)}
                                                                        >
                                                                            <Trash2 />
                                                                            Revoke
                                                                        </DropdownMenuItem>
                                                                    </>
                                                                )}
                                                            </DropdownMenuContent>
                                                        </DropdownMenu>
                                                    </TableCell>
                                                )}
                                            </TableRow>
                                        );
                                    })}
                                </TableBody>
                            </Table>
                        )}
                    </Card>
                </TabsContent>

                <TabsContent value="rollout" className="grid grid-cols-[minmax(0,1fr)] gap-4">
                    <div className="grid grid-cols-[minmax(0,1fr)] gap-4 lg:grid-cols-2">
                        <Card>
                            <CardHeader>
                                <CardTitle>Developer login</CardTitle>
                                <CardDescription>Self-service setup for individual workstations</CardDescription>
                            </CardHeader>
                            <CardContent>
                                <ol className="grid grid-cols-[minmax(0,1fr)] gap-5">
                                    <Step n={1} title="Sign in from the terminal">
                                        <CodeBlock code={singleCmdLogin} />
                                    </Step>
                                    <Step
                                        n={2}
                                        title="Approve the device"
                                        description="The CLI opens a browser page where the user confirms the code."
                                    />
                                    <Step
                                        n={3}
                                        title="Install the background service"
                                        description="Registers the launchd or systemd daemon. It installs new signed releases automatically; add --no-auto-update to turn that off."
                                    >
                                        <CodeBlock code="spanley install-service" />
                                    </Step>
                                </ol>
                            </CardContent>
                        </Card>

                        <Card>
                            <CardHeader>
                                <CardTitle>MDM rollout</CardTitle>
                                <CardDescription>
                                    Deploy to managed devices with Jamf, Kandji, or Intune
                                </CardDescription>
                            </CardHeader>
                            <CardContent>
                                <ol className="grid grid-cols-[minmax(0,1fr)] gap-5">
                                    <Step
                                        n={1}
                                        title="Create an enrollment token"
                                        description="Each device exchanges it for its own credential."
                                    >
                                        {canManage && (
                                            <Button
                                                variant="outline"
                                                size="sm"
                                                className="w-fit"
                                                onClick={() => setTokenModalOpen(true)}
                                            >
                                                <Plus />
                                                Create token
                                            </Button>
                                        )}
                                    </Step>
                                    <Step n={2} title="Enroll a verified Spanley CLI binary">
                                        <CodeBlock code={oneLineEnroll} />
                                    </Step>
                                    <Step
                                        n={3}
                                        title="Or deploy as an MDM script"
                                        description="Pass the organization enrollment token through --token-stdin or SPANLEY_ENROLL_TOKEN so secrets stay out of command-line arguments and shell logs."
                                    >
                                        <CodeBlock code={jamfScript} />
                                    </Step>
                                </ol>
                            </CardContent>
                        </Card>
                    </div>

                    <Card className="gap-0 pb-0">
                        <CardHeader className="border-b pb-6">
                            <CardTitle>Enrollment tokens</CardTitle>
                            <CardDescription>Used by MDM scripts to enroll devices</CardDescription>
                            {canManage && (
                                <CardAction>
                                    <Button size="sm" variant="outline" onClick={() => setTokenModalOpen(true)}>
                                        <Plus />
                                        Create token
                                    </Button>
                                </CardAction>
                            )}
                        </CardHeader>
                        {enrollmentTokens.length === 0 ? (
                            <EmptyState
                                icon={KeyRound}
                                title="No enrollment tokens"
                                description="Create a token to enroll devices through MDM."
                            />
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow className="hover:bg-transparent">
                                        <TableHead>Name</TableHead>
                                        <TableHead>Prefix</TableHead>
                                        <TableHead>Scopes</TableHead>
                                        <TableHead className="text-right">Uses</TableHead>
                                        <TableHead>Status</TableHead>
                                        {canManage && (
                                            <TableHead className="w-24">
                                                <span className="sr-only">Actions</span>
                                            </TableHead>
                                        )}
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {enrollmentTokens.map((tok) => (
                                        <TableRow key={tok.id}>
                                            <TableCell className="font-medium">{tok.name}</TableCell>
                                            <TableCell className="font-mono text-xs text-muted-foreground">
                                                {tok.token_prefix}…
                                            </TableCell>
                                            <TableCell>
                                                <ScopeBadges scopes={tok.scopes ?? []} />
                                            </TableCell>
                                            <TableCell className="text-right tabular-nums">
                                                {tok.uses_count}
                                                <span className="text-muted-foreground">
                                                    {tok.max_uses ? ` / ${tok.max_uses}` : ' / ∞'}
                                                </span>
                                            </TableCell>
                                            <TableCell>
                                                <Badge variant={tok.revoked_at ? 'destructive' : 'success'}>
                                                    {tok.revoked_at ? 'Revoked' : 'Active'}
                                                </Badge>
                                            </TableCell>
                                            {canManage && (
                                                <TableCell className="text-right">
                                                    {!tok.revoked_at && (
                                                        <Button
                                                            variant="ghost"
                                                            size="sm"
                                                            className="text-destructive hover:text-destructive"
                                                            onClick={() =>
                                                                router.delete(`/enrollment-tokens/${tok.id}`)
                                                            }
                                                        >
                                                            Revoke
                                                        </Button>
                                                    )}
                                                </TableCell>
                                            )}
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </Card>
                </TabsContent>

                <TabsContent value="commands">
                    <Card className="gap-0 pb-0">
                        <CardHeader className="border-b pb-6">
                            <CardTitle>Remote commands</CardTitle>
                            <CardDescription>
                                Commands sent to devices with the{' '}
                                <code className="font-mono text-xs">command:exec</code> scope
                            </CardDescription>
                        </CardHeader>
                        {recentCommands.length === 0 ? (
                            <EmptyState
                                icon={Terminal}
                                title="No commands yet"
                                description="Use Run command from a device's actions menu to queue diagnostics or a sync."
                            />
                        ) : (
                            <ul className="divide-y">
                                {recentCommands.map((cmd) => {
                                    const dev = devices.find((d) => d.id === cmd.device_id);
                                    return (
                                        <li key={cmd.id} className="px-6 py-4">
                                            <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
                                                <div className="flex min-w-0 items-center gap-3">
                                                    <Badge variant="muted" className="font-mono">
                                                        {cmd.command_type}
                                                    </Badge>
                                                    <span className="truncate">
                                                        {dev ? dev.name : `Device #${cmd.device_id}`}
                                                        {dev && (
                                                            <span className="ml-2 font-mono text-xs text-muted-foreground">
                                                                {dev.hostname}
                                                            </span>
                                                        )}
                                                    </span>
                                                </div>
                                                <div className="flex items-center gap-3">
                                                    <Badge variant={commandStatusVariant(cmd.status)}>
                                                        {capitalize(cmd.status)}
                                                    </Badge>
                                                    <span className="text-muted-foreground">
                                                        {formatRelativeTime(cmd.created_at)}
                                                    </span>
                                                </div>
                                            </div>
                                            {cmd.output && (
                                                <pre className="mt-3 max-h-64 overflow-auto rounded-md border bg-muted/30 px-3 py-2.5 font-mono text-xs leading-relaxed">
                                                    {cmd.output}
                                                </pre>
                                            )}
                                        </li>
                                    );
                                })}
                            </ul>
                        )}
                    </Card>
                </TabsContent>
            </Tabs>

            {/* Edit device */}
            <Dialog open={!!editingDevice} onOpenChange={(open) => !open && setEditingDevice(null)}>
                <DialogContent className="sm:max-w-xl">
                    <form onSubmit={saveDevice} className="grid gap-6">
                        <DialogHeader>
                            <DialogTitle>Configure device</DialogTitle>
                            <DialogDescription>
                                Changes apply on the next heartbeat from{' '}
                                <span className="font-mono text-xs">{editingDevice?.hostname}</span>.
                            </DialogDescription>
                        </DialogHeader>

                        <div className="grid gap-4 sm:grid-cols-2">
                            <div className="grid gap-2">
                                <Label htmlFor="device-name">Name</Label>
                                <Input
                                    id="device-name"
                                    value={editName}
                                    onChange={(e) => setEditName(e.target.value)}
                                />
                            </div>
                            <div className="grid gap-2">
                                <Label htmlFor="device-status">Status</Label>
                                <NativeSelect
                                    id="device-status"
                                    className="w-full"
                                    value={editStatus}
                                    onChange={(e) => setEditStatus(e.target.value as 'active' | 'paused' | 'revoked')}
                                >
                                    <option value="active">Active</option>
                                    <option value="paused">Paused</option>
                                    <option value="revoked">Revoked</option>
                                </NativeSelect>
                            </div>
                        </div>

                        <div className="grid gap-2">
                            <Label htmlFor="device-interval">Sync interval</Label>
                            <Input
                                id="device-interval"
                                type="number"
                                min={5}
                                max={3600}
                                className="tabular-nums"
                                value={editInterval}
                                onChange={(e) => setEditInterval(Number(e.target.value))}
                            />
                            <p className="text-sm text-muted-foreground">Seconds between uploads, 5 to 3600.</p>
                        </div>

                        <div className="grid gap-3">
                            <Label>Watched agents</Label>
                            <p className="text-sm text-muted-foreground">
                                Collection pauses when no selected agent is allowed by the organization.
                            </p>
                            <div className="grid gap-3 sm:grid-cols-2">
                                {availableAgents.map((agent) => (
                                    <label key={agent} className="flex cursor-pointer items-center gap-2.5 text-sm">
                                        <Checkbox
                                            checked={editAgents.includes(agent)}
                                            onCheckedChange={(checked) => toggleAgent(agent, checked === true)}
                                        />
                                        <AgentLogo agentType={agent} className="size-3.5" />
                                        {getAgentMeta(agent).label}
                                    </label>
                                ))}
                            </div>
                        </div>

                        <div className="divide-y rounded-lg border">
                            <div className="flex items-center justify-between gap-4 p-4">
                                <div>
                                    <p className="text-sm font-medium">Redact secrets</p>
                                    <p className="text-sm text-muted-foreground">
                                        Mask API keys and bearer tokens before upload.
                                    </p>
                                </div>
                                <Switch checked={editRedact} onCheckedChange={setEditRedact} />
                            </div>
                            <div className="flex items-center justify-between gap-4 p-4">
                                <div>
                                    <p className="text-sm font-medium">Allow remote commands</p>
                                    <p className="text-sm text-muted-foreground">
                                        Permit audited diagnostics and sync requests.
                                    </p>
                                </div>
                                <Switch checked={editRemoteCmds} onCheckedChange={setEditRemoteCmds} />
                            </div>
                        </div>

                        <DialogFooter>
                            <Button type="button" variant="outline" onClick={() => setEditingDevice(null)}>
                                Cancel
                            </Button>
                            <Button type="submit">Save changes</Button>
                        </DialogFooter>
                    </form>
                </DialogContent>
            </Dialog>

            {/* Assign to member */}
            <Dialog open={!!assigningDevice} onOpenChange={(open) => !open && setAssigningDevice(null)}>
                <DialogContent>
                    <form onSubmit={saveAssignment} className="grid gap-6">
                        <DialogHeader>
                            <DialogTitle>Assign device</DialogTitle>
                            <DialogDescription>
                                <span className="font-mono text-xs">{assigningDevice?.hostname}</span> reports user{' '}
                                <span className="font-mono text-xs">{assigningDevice?.os_username}</span>
                                {assigningDevice?.git_email && (
                                    <>
                                        {' '}
                                        and git email{' '}
                                        <span className="font-mono text-xs">{assigningDevice.git_email}</span>
                                    </>
                                )}
                                .
                            </DialogDescription>
                        </DialogHeader>
                        <div className="grid gap-2">
                            <Label htmlFor="assign-member">Member</Label>
                            <NativeSelect
                                id="assign-member"
                                className="w-full"
                                value={assignForm.data.user_id}
                                onChange={(e) => assignForm.setData('user_id', e.target.value)}
                            >
                                <option value="">Unassigned</option>
                                {assignees.map((a) => (
                                    <option key={a.id} value={a.id}>
                                        {a.name} ({a.email})
                                    </option>
                                ))}
                            </NativeSelect>
                            {assignForm.errors.user_id && (
                                <p className="text-sm text-destructive">{assignForm.errors.user_id}</p>
                            )}
                            <p className="text-sm text-muted-foreground">
                                Not listed?{' '}
                                <Link href="/team" className="text-foreground underline underline-offset-4">
                                    Add them in Team
                                </Link>
                                . Removing a member from the organization revokes their devices.
                            </p>
                        </div>
                        <label className="flex cursor-pointer items-start gap-2.5 text-sm">
                            <Checkbox
                                className="mt-0.5"
                                checked={assignForm.data.include_past_sessions}
                                onCheckedChange={(checked) =>
                                    assignForm.setData('include_past_sessions', checked === true)
                                }
                            />
                            <span>
                                Include past sessions
                                <span className="block text-muted-foreground">
                                    Turn off when handing the device to someone new.
                                </span>
                            </span>
                        </label>
                        <DialogFooter>
                            <Button type="button" variant="outline" onClick={() => setAssigningDevice(null)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={assignForm.processing}>
                                Save
                            </Button>
                        </DialogFooter>
                    </form>
                </DialogContent>
            </Dialog>

            {/* Run command */}
            <Dialog open={!!commandDevice} onOpenChange={(open) => !open && setCommandDevice(null)}>
                <DialogContent>
                    <form onSubmit={sendCommand} className="grid gap-6">
                        <DialogHeader>
                            <DialogTitle>Run command</DialogTitle>
                            <DialogDescription>
                                Runs on <span className="font-mono text-xs">{commandDevice?.hostname}</span> at its next
                                heartbeat. Commands are allowlisted and recorded in the audit log.
                            </DialogDescription>
                        </DialogHeader>
                        <div className="grid gap-2">
                            <Label htmlFor="command-type">Command</Label>
                            <NativeSelect
                                id="command-type"
                                className="w-full"
                                value={selectedCmdType}
                                onChange={(e) => setSelectedCmdType(e.target.value)}
                            >
                                <option value="diagnostics">
                                    Diagnostics — collect daemon health and source counts
                                </option>
                                <option value="sync_now">Sync now — upload pending traces immediately</option>
                                <option value="list_sources">List sources — report discovered trace files</option>
                                <option value="pause">Pause — stop local trace collection</option>
                                <option value="resume">Resume — restart local trace collection</option>
                            </NativeSelect>
                        </div>
                        <DialogFooter>
                            <Button type="button" variant="outline" onClick={() => setCommandDevice(null)}>
                                Cancel
                            </Button>
                            <Button type="submit">Queue command</Button>
                        </DialogFooter>
                    </form>
                </DialogContent>
            </Dialog>

            {/* Create enrollment token */}
            <Dialog open={tokenModalOpen} onOpenChange={setTokenModalOpen}>
                <DialogContent className="sm:max-w-xl">
                    <form onSubmit={createToken} className="grid gap-6">
                        <DialogHeader>
                            <DialogTitle>Create enrollment token</DialogTitle>
                            <DialogDescription>
                                Distribute through your MDM to enroll devices with scoped credentials.
                            </DialogDescription>
                        </DialogHeader>

                        <div className="grid gap-2">
                            <Label htmlFor="token-name">Name</Label>
                            <Input
                                id="token-name"
                                value={tokenForm.data.name}
                                onChange={(e) => tokenForm.setData('name', e.target.value)}
                                placeholder="Jamf Pro — Engineering Macs"
                                required
                            />
                            {tokenForm.errors.name && (
                                <p className="text-sm text-destructive">{tokenForm.errors.name}</p>
                            )}
                        </div>

                        <div className="grid gap-4 sm:grid-cols-2">
                            <div className="grid gap-2">
                                <Label htmlFor="token-team">Default team</Label>
                                <NativeSelect
                                    id="token-team"
                                    className="w-full"
                                    value={tokenForm.data.team_id}
                                    onChange={(e) => tokenForm.setData('team_id', e.target.value)}
                                >
                                    <option value="">Organization-wide</option>
                                    {teams.map((t) => (
                                        <option key={t.id} value={t.id}>
                                            {t.name}
                                        </option>
                                    ))}
                                </NativeSelect>
                            </div>
                            <div className="grid gap-2">
                                <Label htmlFor="token-expires">Expires in (days)</Label>
                                <Input
                                    id="token-expires"
                                    type="number"
                                    min={1}
                                    max={365}
                                    className="tabular-nums"
                                    value={tokenForm.data.expires_in_days}
                                    onChange={(e) => tokenForm.setData('expires_in_days', Number(e.target.value))}
                                />
                            </div>
                        </div>

                        <div className="grid gap-2">
                            <Label htmlFor="token-max-uses">Maximum enrollments</Label>
                            <Input
                                id="token-max-uses"
                                type="number"
                                min={1}
                                placeholder="Unlimited"
                                className="tabular-nums"
                                value={tokenForm.data.max_uses}
                                onChange={(e) => tokenForm.setData('max_uses', e.target.value)}
                            />
                            <p className="text-sm text-muted-foreground">Leave blank for no limit.</p>
                        </div>

                        <div className="grid gap-3">
                            <Label>Scopes</Label>
                            <div className="grid gap-3 sm:grid-cols-2">
                                {availableScopes.map((sc) => (
                                    <label key={sc} className="flex cursor-pointer items-center gap-2.5">
                                        <Checkbox
                                            checked={tokenForm.data.scopes.includes(sc)}
                                            onCheckedChange={(checked) => toggleScope(sc, checked === true)}
                                        />
                                        <span className="font-mono text-xs">{sc}</span>
                                    </label>
                                ))}
                            </div>
                        </div>

                        <DialogFooter>
                            <Button type="button" variant="outline" onClick={() => setTokenModalOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={tokenForm.processing}>
                                Create token
                            </Button>
                        </DialogFooter>
                    </form>
                </DialogContent>
            </Dialog>

            {/* Created token reveal */}
            <Dialog open={revealOpen && createdToken !== null} onOpenChange={setRevealOpen}>
                <DialogContent className="sm:max-w-xl">
                    <DialogHeader>
                        <DialogTitle>Enrollment token created</DialogTitle>
                        <DialogDescription>Copy this token now. It will not be shown again.</DialogDescription>
                    </DialogHeader>
                    {createdToken && (
                        <CodeBlock code={createdToken} className="break-all [&_pre]:whitespace-pre-wrap" />
                    )}
                    <p className="text-sm text-muted-foreground">
                        The rollout commands on this page now include this token.
                    </p>
                    <DialogFooter>
                        <Button onClick={() => setRevealOpen(false)}>Done</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </AppLayout>
    );
}
