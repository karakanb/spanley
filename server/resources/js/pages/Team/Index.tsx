import { router, useForm, usePage } from '@inertiajs/react';
import { Link2, Mail, Plus, Trash2, UserPlus, Users } from 'lucide-react';
import * as React from 'react';
import { CopyButton } from '@/components/CopyButton';
import { EmptyState } from '@/components/EmptyState';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect } from '@/components/ui/native-select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import AppLayout from '@/layouts/AppLayout';
import { formatRelativeTime, initials } from '@/lib/utils';
import type { OrganizationInvitation, OrganizationMember, SharedPageProps, Team } from '@/types';

interface TeamIndexProps {
    members: OrganizationMember[];
    invitations: OrganizationInvitation[];
    teams: Team[];
    memberStats: {
        user_id: number;
        device_count: number;
        session_count: number;
    }[];
    canManage: boolean;
    linksSuffice: boolean;
    appUrl: string;
}

type TabId = 'members' | 'invites' | 'groups';

const ROLE_LABELS: Record<string, string> = {
    owner: 'Owner',
    admin: 'Admin',
    member: 'Member',
    viewer: 'Viewer',
};

const roleLabel = (role: string) => ROLE_LABELS[role] ?? role;

export default function TeamIndex({
    members,
    invitations,
    teams,
    memberStats,
    canManage,
    linksSuffice,
    appUrl,
}: TeamIndexProps) {
    const page = usePage<SharedPageProps>();
    const isOwner = page.props.auth.role === 'owner';
    const flash = (page.flash ?? {}) as Record<string, unknown>;
    const inviteUrl = typeof flash.inviteUrl === 'string' ? flash.inviteUrl : null;

    const [activeTab, setActiveTab] = React.useState<TabId>('members');
    const [inviteOpen, setInviteOpen] = React.useState(false);
    const [groupOpen, setGroupOpen] = React.useState(false);
    const [memberOpen, setMemberOpen] = React.useState(false);
    const [managedTeamId, setManagedTeamId] = React.useState<number | null>(null);
    const [savingUserId, setSavingUserId] = React.useState<number | null>(null);
    const managedTeam = teams.find((t) => t.id === managedTeamId);

    const inviteForm = useForm({
        emails: '',
        role: 'member',
        team_id: '' as string | number,
    });

    const memberForm = useForm({
        name: '',
        email: '',
        team_id: '' as string | number,
    });

    const groupForm = useForm({
        name: '',
        description: '',
    });

    const statsMap = React.useMemo(() => {
        const m = new Map<number, { device_count: number; session_count: number }>();
        for (const s of memberStats) m.set(s.user_id, s);
        return m;
    }, [memberStats]);

    const submitInvite = (e: React.FormEvent) => {
        e.preventDefault();
        inviteForm.transform((data) => ({
            ...data,
            team_id: data.team_id ? Number(data.team_id) : null,
        }));
        inviteForm.post('/team/invitations', {
            onSuccess: () => {
                inviteForm.reset();
                setInviteOpen(false);
                setActiveTab('invites');
            },
        });
    };

    const submitMember = (e: React.FormEvent) => {
        e.preventDefault();
        memberForm.transform((data) => ({
            ...data,
            team_id: data.team_id ? Number(data.team_id) : null,
        }));
        memberForm.post('/team/members', {
            onSuccess: () => {
                memberForm.reset();
                setMemberOpen(false);
                setActiveTab('members');
            },
        });
    };

    const inviteMember = (email: string) => {
        inviteForm.setData('emails', email);
        setInviteOpen(true);
    };

    const toggleTeamMember = (team: Team, userId: number, join: boolean) => {
        const options = {
            preserveState: true,
            preserveScroll: true,
            onStart: () => setSavingUserId(userId),
            onFinish: () => setSavingUserId(null),
        };
        if (join) router.post(`/team/groups/${team.id}/members`, { user_id: userId }, options);
        else router.delete(`/team/groups/${team.id}/members/${userId}`, options);
    };

    const submitGroup = (e: React.FormEvent) => {
        e.preventDefault();
        groupForm.post('/team/groups', {
            onSuccess: () => {
                groupForm.reset();
                setGroupOpen(false);
                setActiveTab('groups');
            },
        });
    };

    const updateRole = (memberId: number, role: string) => {
        router.patch(`/team/members/${memberId}`, { role });
    };

    return (
        <AppLayout
            title="Team"
            subtitle="Manage members, invitations, and teams."
            actions={
                canManage && (
                    <>
                        <Button variant="outline" size="sm" onClick={() => setGroupOpen(true)}>
                            <Plus />
                            New team
                        </Button>
                        <Button variant="outline" size="sm" onClick={() => setMemberOpen(true)}>
                            <Plus />
                            Add without login
                        </Button>
                        <Button size="sm" onClick={() => setInviteOpen(true)}>
                            <UserPlus />
                            Invite members
                        </Button>
                    </>
                )
            }
        >
            {inviteUrl && (
                <Alert variant="success" className="mb-4">
                    <Link2 />
                    <AlertTitle>Invite link created</AlertTitle>
                    <AlertDescription className="flex w-full flex-wrap items-center justify-between gap-3">
                        <code className="min-w-0 font-mono text-xs break-all text-foreground">{inviteUrl}</code>
                        <CopyButton value={inviteUrl} label="Copy link" variant="outline" />
                    </AlertDescription>
                </Alert>
            )}

            <Tabs value={activeTab} onValueChange={(v) => setActiveTab(v as TabId)}>
                <TabsList>
                    <TabsTrigger value="members">
                        Members
                        <span className="text-muted-foreground tabular-nums">{members.length}</span>
                    </TabsTrigger>
                    {canManage && (
                        <TabsTrigger value="invites">
                            Invitations
                            <span className="text-muted-foreground tabular-nums">{invitations.length}</span>
                        </TabsTrigger>
                    )}
                    <TabsTrigger value="groups">
                        Teams
                        <span className="text-muted-foreground tabular-nums">{teams.length}</span>
                    </TabsTrigger>
                </TabsList>

                <TabsContent value="members">
                    <Card className="gap-0 pb-0">
                        <CardHeader className="border-b pb-6">
                            <CardTitle>Members</CardTitle>
                            <CardDescription>People in this organization</CardDescription>
                        </CardHeader>
                        {members.length === 0 ? (
                            <EmptyState className="py-16" icon={Users} title="No members yet" />
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow className="hover:bg-transparent">
                                        <TableHead>Member</TableHead>
                                        <TableHead>Title</TableHead>
                                        <TableHead>Role</TableHead>
                                        <TableHead className="text-right">Devices</TableHead>
                                        <TableHead className="text-right">Sessions</TableHead>
                                        <TableHead className="text-right">Joined</TableHead>
                                        {canManage && (
                                            <TableHead className="w-12">
                                                <span className="sr-only">Actions</span>
                                            </TableHead>
                                        )}
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {members.map((m) => {
                                        const st = statsMap.get(m.user_id);
                                        const editable =
                                            canManage &&
                                            m.user_id !== page.props.auth.user?.id &&
                                            (isOwner || m.role !== 'owner');
                                        return (
                                            <TableRow key={m.id}>
                                                <TableCell>
                                                    <div className="flex items-center gap-3">
                                                        <Avatar>
                                                            {m.user?.avatar_url && (
                                                                <AvatarImage src={m.user.avatar_url} alt="" />
                                                            )}
                                                            <AvatarFallback>{initials(m.user?.name)}</AvatarFallback>
                                                        </Avatar>
                                                        <div className="min-w-0">
                                                            <div className="truncate font-medium">{m.user?.name}</div>
                                                            <div className="truncate text-xs text-muted-foreground">
                                                                {m.user?.email}
                                                            </div>
                                                        </div>
                                                    </div>
                                                </TableCell>
                                                <TableCell>
                                                    <div>{m.title || '—'}</div>
                                                    <div className="text-xs text-muted-foreground">
                                                        {m.department ||
                                                            (m.external_id ? 'Google Workspace' : 'Direct')}
                                                    </div>
                                                </TableCell>
                                                <TableCell>
                                                    {m.login_disabled ? (
                                                        <div className="flex items-center gap-2">
                                                            <Badge variant="muted">No login</Badge>
                                                            {canManage && m.user && (
                                                                <Button
                                                                    variant="ghost"
                                                                    size="sm"
                                                                    aria-label={`Invite ${m.user.name}`}
                                                                    onClick={() => inviteMember(m.user!.email)}
                                                                >
                                                                    Invite
                                                                </Button>
                                                            )}
                                                        </div>
                                                    ) : editable ? (
                                                        <NativeSelect
                                                            className="w-28 [&_select]:h-8"
                                                            value={m.role}
                                                            onChange={(e) => updateRole(m.id, e.target.value)}
                                                            aria-label={`Role for ${m.user?.name ?? 'member'}`}
                                                        >
                                                            {isOwner && <option value="owner">Owner</option>}
                                                            <option value="admin">Admin</option>
                                                            <option value="member">Member</option>
                                                            <option value="viewer">Viewer</option>
                                                        </NativeSelect>
                                                    ) : (
                                                        <Badge variant="muted">{roleLabel(m.role)}</Badge>
                                                    )}
                                                </TableCell>
                                                <TableCell className="text-right tabular-nums">
                                                    {st?.device_count ?? 0}
                                                </TableCell>
                                                <TableCell className="text-right tabular-nums">
                                                    {st?.session_count ?? 0}
                                                </TableCell>
                                                <TableCell className="text-right text-muted-foreground">
                                                    {formatRelativeTime(m.joined_at)}
                                                </TableCell>
                                                {canManage && (
                                                    <TableCell className="text-right">
                                                        <Button
                                                            variant="ghost"
                                                            size="icon-sm"
                                                            className="text-muted-foreground hover:text-destructive"
                                                            disabled={!editable}
                                                            aria-label={`Remove ${m.user?.name ?? 'member'}`}
                                                            onClick={() => {
                                                                if (
                                                                    window.confirm(
                                                                        `Remove ${m.user?.name} from organization?`,
                                                                    )
                                                                ) {
                                                                    router.delete(`/team/members/${m.id}`);
                                                                }
                                                            }}
                                                        >
                                                            <Trash2 />
                                                        </Button>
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

                {canManage && (
                    <TabsContent value="invites">
                        <Card className="gap-0 pb-0">
                            <CardHeader className="border-b pb-6">
                                <CardTitle>Pending invitations</CardTitle>
                                <CardDescription>Invites that have not been accepted yet</CardDescription>
                                {canManage && (
                                    <CardAction>
                                        <Button variant="outline" size="sm" onClick={() => setInviteOpen(true)}>
                                            <UserPlus />
                                            Invite
                                        </Button>
                                    </CardAction>
                                )}
                            </CardHeader>
                            {invitations.length === 0 ? (
                                <EmptyState
                                    className="py-16"
                                    icon={Mail}
                                    title="No pending invitations"
                                    description="Invite teammates by email to give them access."
                                />
                            ) : (
                                <Table>
                                    <TableHeader>
                                        <TableRow className="hover:bg-transparent">
                                            <TableHead>Email</TableHead>
                                            <TableHead>Role</TableHead>
                                            <TableHead>Team</TableHead>
                                            <TableHead>Expires</TableHead>
                                            <TableHead className="text-right">
                                                <span className="sr-only">Actions</span>
                                            </TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {invitations.map((inv) => {
                                            const link = `${appUrl.replace(/\/$/, '')}/invitations/${inv.token}`;
                                            return (
                                                <TableRow key={inv.id}>
                                                    <TableCell className="font-medium">{inv.email}</TableCell>
                                                    <TableCell>
                                                        <Badge variant="muted">{roleLabel(inv.role)}</Badge>
                                                    </TableCell>
                                                    <TableCell className="text-muted-foreground">
                                                        {inv.team?.name || '—'}
                                                    </TableCell>
                                                    <TableCell className="text-muted-foreground tabular-nums">
                                                        {new Date(inv.expires_at).toLocaleDateString()}
                                                    </TableCell>
                                                    <TableCell className="text-right">
                                                        <div className="flex justify-end gap-2">
                                                            <CopyButton
                                                                value={link}
                                                                label="Copy link"
                                                                variant="outline"
                                                            />
                                                            {canManage && (
                                                                <Button
                                                                    variant="ghost"
                                                                    size="sm"
                                                                    className="text-muted-foreground hover:text-destructive"
                                                                    onClick={() =>
                                                                        router.delete(`/team/invitations/${inv.id}`)
                                                                    }
                                                                >
                                                                    Revoke
                                                                </Button>
                                                            )}
                                                        </div>
                                                    </TableCell>
                                                </TableRow>
                                            );
                                        })}
                                    </TableBody>
                                </Table>
                            )}
                        </Card>
                    </TabsContent>
                )}

                <TabsContent value="groups">
                    <Card className="gap-0 pb-0">
                        <CardHeader className="border-b pb-6">
                            <CardTitle>Teams</CardTitle>
                            <CardDescription>Group members to filter analytics and enrollment</CardDescription>
                            {canManage && (
                                <CardAction>
                                    <Button variant="outline" size="sm" onClick={() => setGroupOpen(true)}>
                                        <Plus />
                                        New team
                                    </Button>
                                </CardAction>
                            )}
                        </CardHeader>
                        {teams.length === 0 ? (
                            <EmptyState
                                className="py-16"
                                icon={Users}
                                title="No teams yet"
                                description="Create a team to group members by squad or department."
                            />
                        ) : (
                            <Table>
                                <TableHeader>
                                    <TableRow className="hover:bg-transparent">
                                        <TableHead>Team</TableHead>
                                        <TableHead>Slug</TableHead>
                                        <TableHead>Source</TableHead>
                                        <TableHead className="text-right">Members</TableHead>
                                        {canManage && (
                                            <TableHead className="w-12">
                                                <span className="sr-only">Actions</span>
                                            </TableHead>
                                        )}
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {teams.map((t) => (
                                        <TableRow key={t.id}>
                                            <TableCell className="max-w-80">
                                                <div className="truncate font-medium">{t.name}</div>
                                                {t.description && (
                                                    <div className="truncate text-xs text-muted-foreground">
                                                        {t.description}
                                                    </div>
                                                )}
                                            </TableCell>
                                            <TableCell className="font-mono text-xs text-muted-foreground">
                                                {t.slug}
                                            </TableCell>
                                            <TableCell>
                                                <Badge variant="muted">
                                                    {t.external_id ? 'Google Workspace' : 'Manual'}
                                                </Badge>
                                            </TableCell>
                                            <TableCell className="text-right tabular-nums">
                                                {canManage && !t.external_id ? (
                                                    <Button
                                                        variant="ghost"
                                                        size="sm"
                                                        aria-label={`Manage members of ${t.name}`}
                                                        onClick={() => setManagedTeamId(t.id)}
                                                    >
                                                        {t.members?.length ?? 0}
                                                        <UserPlus />
                                                    </Button>
                                                ) : (
                                                    (t.members?.length ?? 0)
                                                )}
                                            </TableCell>
                                            {canManage && (
                                                <TableCell className="text-right">
                                                    <Button
                                                        variant="ghost"
                                                        size="icon-sm"
                                                        className="text-muted-foreground hover:text-destructive"
                                                        aria-label={`Delete ${t.name}`}
                                                        onClick={() => router.delete(`/team/groups/${t.id}`)}
                                                    >
                                                        <Trash2 />
                                                    </Button>
                                                </TableCell>
                                            )}
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </Card>
                </TabsContent>
            </Tabs>

            <Dialog open={inviteOpen} onOpenChange={setInviteOpen}>
                <DialogContent>
                    <form onSubmit={submitInvite} className="grid gap-6">
                        <DialogHeader>
                            <DialogTitle>Invite members</DialogTitle>
                            <DialogDescription>
                                Separate email addresses with commas or new lines. Spanley does not email the links, so
                                send each one yourself.{' '}
                                {linksSuffice
                                    ? 'Anyone with a link can join as that person, so share it privately.'
                                    : 'New accounts require an email verification code.'}
                            </DialogDescription>
                        </DialogHeader>
                        <div className="grid gap-4">
                            <div className="grid gap-2">
                                <Label htmlFor="invite-emails">Email addresses</Label>
                                <Textarea
                                    id="invite-emails"
                                    value={inviteForm.data.emails}
                                    onChange={(e) => inviteForm.setData('emails', e.target.value)}
                                    placeholder={'alice@acme.dev\nbob@acme.dev'}
                                    required
                                />
                                {inviteForm.errors.emails && (
                                    <p className="text-sm text-destructive">{inviteForm.errors.emails}</p>
                                )}
                            </div>
                            <div className="grid gap-4 sm:grid-cols-2">
                                <div className="grid gap-2">
                                    <Label htmlFor="invite-role">Role</Label>
                                    <NativeSelect
                                        id="invite-role"
                                        className="w-full"
                                        value={inviteForm.data.role}
                                        onChange={(e) => inviteForm.setData('role', e.target.value)}
                                    >
                                        <option value="member">Member</option>
                                        <option value="admin">Admin</option>
                                        <option value="viewer">Viewer</option>
                                    </NativeSelect>
                                </div>
                                <div className="grid gap-2">
                                    <Label htmlFor="invite-team">Team</Label>
                                    <NativeSelect
                                        id="invite-team"
                                        className="w-full"
                                        value={inviteForm.data.team_id}
                                        onChange={(e) => inviteForm.setData('team_id', e.target.value)}
                                    >
                                        <option value="">None</option>
                                        {teams.map((t) => (
                                            <option key={t.id} value={t.id}>
                                                {t.name}
                                            </option>
                                        ))}
                                    </NativeSelect>
                                </div>
                            </div>
                        </div>
                        <DialogFooter>
                            <Button type="button" variant="outline" onClick={() => setInviteOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={inviteForm.processing}>
                                Create invitations
                            </Button>
                        </DialogFooter>
                    </form>
                </DialogContent>
            </Dialog>

            <Dialog open={memberOpen} onOpenChange={setMemberOpen}>
                <DialogContent>
                    <form onSubmit={submitMember} className="grid gap-6">
                        <DialogHeader>
                            <DialogTitle>Add member without login</DialogTitle>
                            <DialogDescription>
                                They can own devices and appear in analytics, but cannot sign in. No email is sent. You
                                can invite them later.
                            </DialogDescription>
                        </DialogHeader>
                        <div className="grid gap-4">
                            <div className="grid gap-2">
                                <Label htmlFor="member-name">Name</Label>
                                <Input
                                    id="member-name"
                                    value={memberForm.data.name}
                                    onChange={(e) => memberForm.setData('name', e.target.value)}
                                    required
                                />
                                {memberForm.errors.name && (
                                    <p className="text-sm text-destructive">{memberForm.errors.name}</p>
                                )}
                            </div>
                            <div className="grid gap-2">
                                <Label htmlFor="member-email">Email</Label>
                                <Input
                                    id="member-email"
                                    type="email"
                                    value={memberForm.data.email}
                                    onChange={(e) => memberForm.setData('email', e.target.value)}
                                    required
                                />
                                {memberForm.errors.email && (
                                    <p className="text-sm text-destructive">{memberForm.errors.email}</p>
                                )}
                            </div>
                            <div className="grid gap-2">
                                <Label htmlFor="member-team">Team</Label>
                                <NativeSelect
                                    id="member-team"
                                    className="w-full"
                                    value={memberForm.data.team_id}
                                    onChange={(e) => memberForm.setData('team_id', e.target.value)}
                                >
                                    <option value="">None</option>
                                    {teams.map((t) => (
                                        <option key={t.id} value={t.id}>
                                            {t.name}
                                        </option>
                                    ))}
                                </NativeSelect>
                            </div>
                        </div>
                        <DialogFooter>
                            <Button type="button" variant="outline" onClick={() => setMemberOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={memberForm.processing}>
                                Add member
                            </Button>
                        </DialogFooter>
                    </form>
                </DialogContent>
            </Dialog>

            <Dialog open={!!managedTeam} onOpenChange={(open) => !open && setManagedTeamId(null)}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>{managedTeam?.name} members</DialogTitle>
                        <DialogDescription>
                            Analytics counts a member's usage towards the first team they joined, including past
                            sessions that had no team.
                        </DialogDescription>
                    </DialogHeader>
                    <ul className="-mx-2 grid max-h-80 overflow-y-auto">
                        {managedTeam &&
                            members.map((m) => {
                                const joined = !!managedTeam.members?.some((tm) => tm.user_id === m.user_id);
                                return (
                                    <li key={m.id}>
                                        <label className="flex cursor-pointer items-center gap-3 rounded-md px-2 py-2 hover:bg-accent">
                                            <Checkbox
                                                checked={joined}
                                                disabled={savingUserId !== null}
                                                onCheckedChange={(v) =>
                                                    toggleTeamMember(managedTeam, m.user_id, v === true)
                                                }
                                            />
                                            <span className="min-w-0 text-sm">
                                                <span className="block truncate font-medium">{m.user?.name}</span>
                                                <span className="block truncate text-xs text-muted-foreground">
                                                    {m.user?.email}
                                                </span>
                                            </span>
                                        </label>
                                    </li>
                                );
                            })}
                    </ul>
                    <DialogFooter>
                        <Button type="button" onClick={() => setManagedTeamId(null)}>
                            Done
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            <Dialog open={groupOpen} onOpenChange={setGroupOpen}>
                <DialogContent>
                    <form onSubmit={submitGroup} className="grid gap-6">
                        <DialogHeader>
                            <DialogTitle>New team</DialogTitle>
                            <DialogDescription>Group members by squad or department.</DialogDescription>
                        </DialogHeader>
                        <div className="grid gap-4">
                            <div className="grid gap-2">
                                <Label htmlFor="group-name">Name</Label>
                                <Input
                                    id="group-name"
                                    value={groupForm.data.name}
                                    onChange={(e) => groupForm.setData('name', e.target.value)}
                                    placeholder="Platform"
                                    required
                                />
                                {groupForm.errors.name && (
                                    <p className="text-sm text-destructive">{groupForm.errors.name}</p>
                                )}
                            </div>
                            <div className="grid gap-2">
                                <Label htmlFor="group-description">Description</Label>
                                <Textarea
                                    id="group-description"
                                    value={groupForm.data.description}
                                    onChange={(e) => groupForm.setData('description', e.target.value)}
                                    placeholder="Optional"
                                />
                            </div>
                        </div>
                        <DialogFooter>
                            <Button type="button" variant="outline" onClick={() => setGroupOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={groupForm.processing}>
                                Create team
                            </Button>
                        </DialogFooter>
                    </form>
                </DialogContent>
            </Dialog>
        </AppLayout>
    );
}
