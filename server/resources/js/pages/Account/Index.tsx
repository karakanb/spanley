import { Link, router, useForm, usePage } from '@inertiajs/react';
import { KeyRound } from 'lucide-react';
import * as React from 'react';
import { CodeBlock } from '@/components/CopyButton';
import { EmptyState } from '@/components/EmptyState';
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
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect } from '@/components/ui/native-select';
import { Switch } from '@/components/ui/switch';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import AppLayout from '@/layouts/AppLayout';
import { FieldError } from '@/layouts/AuthLayout';
import { formatRelativeTime } from '@/lib/utils';
import type { APIToken, SharedPageProps } from '@/types';

function PasswordCard() {
    const form = useForm({ current_password: '', password: '', password_confirmation: '' });

    const save = (e: React.FormEvent) => {
        e.preventDefault();
        form.put('/account/password', { preserveScroll: true, onSuccess: () => form.reset() });
    };

    const field = (name: keyof typeof form.data, label: string, autoComplete: string) => (
        <div className="grid content-start gap-2">
            <Label htmlFor={name}>{label}</Label>
            <Input
                id={name}
                type="password"
                autoComplete={autoComplete}
                value={form.data[name]}
                onChange={(e) => form.setData(name, e.target.value)}
                aria-invalid={!!form.errors[name]}
                required
            />
            <FieldError message={form.errors[name]} />
        </div>
    );

    return (
        <form onSubmit={save}>
            <Card>
                <CardHeader>
                    <CardTitle>Password</CardTitle>
                    <CardDescription>Changing it signs you out on your other devices.</CardDescription>
                </CardHeader>
                <CardContent className="grid gap-6 sm:grid-cols-3">
                    {field('current_password', 'Current password', 'current-password')}
                    {field('password', 'New password', 'new-password')}
                    {field('password_confirmation', 'Repeat new password', 'new-password')}
                </CardContent>
                <CardFooter className="justify-end border-t">
                    <Button type="submit" size="sm" disabled={form.processing}>
                        Change password
                    </Button>
                </CardFooter>
            </Card>
        </form>
    );
}

function OtherDevicesDialog({
    hasPassword,
    open,
    onOpenChange,
}: {
    hasPassword: boolean;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const form = useForm({ password: '' });

    const submit = (e: React.FormEvent) => {
        e.preventDefault();
        form.post('/account/other-devices/sign-out', {
            preserveScroll: true,
            onError: () => form.reset('password'),
            onSuccess: () => {
                form.reset();
                onOpenChange(false);
            },
        });
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent>
                <form onSubmit={submit} className="grid gap-4">
                    <DialogHeader>
                        <DialogTitle>Sign out my other devices</DialogTitle>
                        <DialogDescription>
                            Every browser except this one is signed out. The Spanley app on your computers keeps
                            syncing, and your API tokens keep working.
                        </DialogDescription>
                    </DialogHeader>
                    {hasPassword && (
                        <div className="grid gap-2">
                            <Label htmlFor="sign-out-password">Your password</Label>
                            <Input
                                id="sign-out-password"
                                type="password"
                                autoComplete="current-password"
                                value={form.data.password}
                                onChange={(e) => form.setData('password', e.target.value)}
                                aria-invalid={!!form.errors.password}
                                required
                            />
                            <FieldError message={form.errors.password} />
                        </div>
                    )}
                    <DialogFooter>
                        <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                            Cancel
                        </Button>
                        <Button type="submit" disabled={form.processing}>
                            Sign out other devices
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    );
}

function CreateTokenDialog({
    organization,
    open,
    onOpenChange,
}: {
    organization: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const form = useForm({ name: '', transcripts: false, expires_days: 90 });

    const submit = (e: React.FormEvent) => {
        e.preventDefault();
        form.post('/account/tokens', {
            preserveScroll: true,
            onSuccess: () => {
                form.reset();
                onOpenChange(false);
            },
        });
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent>
                <form onSubmit={submit} className="grid gap-5">
                    <DialogHeader>
                        <DialogTitle>Create API token</DialogTitle>
                        <DialogDescription>
                            It reads {organization} and can&apos;t change anything. It stops working if you lose access.
                        </DialogDescription>
                    </DialogHeader>
                    <div className="grid gap-2">
                        <Label htmlFor="token-name">Name</Label>
                        <Input
                            id="token-name"
                            placeholder="Metabase"
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                            aria-invalid={!!form.errors.name}
                            maxLength={120}
                            required
                        />
                        <FieldError message={form.errors.name} />
                    </div>
                    <div className="grid gap-2">
                        <Label htmlFor="token-expiry">Expires</Label>
                        <NativeSelect
                            id="token-expiry"
                            value={form.data.expires_days}
                            onChange={(e) => form.setData('expires_days', Number(e.target.value))}
                        >
                            <option value={30}>In 30 days</option>
                            <option value={90}>In 90 days</option>
                            <option value={365}>In a year</option>
                            <option value={0}>Never</option>
                        </NativeSelect>
                    </div>
                    <div className="flex items-center justify-between gap-4">
                        <div className="grid gap-1">
                            <Label htmlFor="token-transcripts">Include conversations</Label>
                            <p className="text-sm text-muted-foreground">
                                Without this, the token reads usage, cost and session details, including titles and
                                summaries.
                            </p>
                        </div>
                        <Switch
                            id="token-transcripts"
                            checked={form.data.transcripts}
                            onCheckedChange={(v) => form.setData('transcripts', v)}
                        />
                    </div>
                    <DialogFooter>
                        <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                            Cancel
                        </Button>
                        <Button type="submit" disabled={form.processing}>
                            Create token
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    );
}

export default function AccountIndex({
    hasPassword,
    twoFactor,
    tokens,
    apiURL,
}: {
    hasPassword: boolean;
    twoFactor: boolean;
    tokens: APIToken[];
    apiURL: string;
}) {
    const page = usePage<SharedPageProps>();
    const { user, organization } = page.props.auth;
    const newToken = (page.flash as Record<string, unknown> | undefined)?.api_token;
    const [signingOut, setSigningOut] = React.useState(false);
    const [creating, setCreating] = React.useState(false);
    const [revoking, setRevoking] = React.useState<APIToken | null>(null);

    return (
        <AppLayout title="Account" subtitle={`Signed in as ${user?.email}.`}>
            <div className="grid max-w-3xl gap-4">
                {hasPassword ? (
                    <>
                        <PasswordCard />
                        <Card>
                            <CardHeader>
                                <CardTitle className="flex items-center gap-2">
                                    Two-factor login{' '}
                                    <Badge variant={twoFactor ? 'success' : 'muted'}>{twoFactor ? 'On' : 'Off'}</Badge>
                                </CardTitle>
                                <CardDescription>
                                    Ask for a code from your authenticator app when you sign in with your password.
                                </CardDescription>
                                <CardAction>
                                    <Button asChild variant="outline" size="sm">
                                        <Link href="/account/two-factor">{twoFactor ? 'Manage' : 'Set up'}</Link>
                                    </Button>
                                </CardAction>
                            </CardHeader>
                        </Card>
                    </>
                ) : (
                    <Card>
                        <CardHeader>
                            <CardTitle>Sign-in</CardTitle>
                            <CardDescription>
                                You sign in with Google. Your password and two-step verification are managed there.
                            </CardDescription>
                        </CardHeader>
                    </Card>
                )}

                <Card>
                    <CardHeader>
                        <CardTitle>Other devices</CardTitle>
                        <CardDescription>
                            Sign out everywhere except here, for example after using a shared computer.
                        </CardDescription>
                        <CardAction>
                            <Button variant="outline" size="sm" onClick={() => setSigningOut(true)}>
                                Sign out
                            </Button>
                        </CardAction>
                    </CardHeader>
                </Card>

                <Card className="gap-0 pb-0">
                    <CardHeader className="border-b pb-6">
                        <CardTitle>API tokens</CardTitle>
                        <CardDescription>Read-only access for your scripts and BI tools.</CardDescription>
                        <CardAction>
                            <Button size="sm" onClick={() => setCreating(true)}>
                                Create token
                            </Button>
                        </CardAction>
                    </CardHeader>
                    {typeof newToken === 'string' && (
                        <CardContent className="grid gap-3 border-b py-6">
                            <p className="text-sm">
                                Copy your new token now.{' '}
                                <span className="text-muted-foreground">You won&apos;t see it again.</span>
                            </p>
                            <CodeBlock code={newToken} />
                            <p className="text-sm text-muted-foreground">Try it:</p>
                            <CodeBlock code={`curl -H "Authorization: Bearer $SPANLEY_TOKEN" ${apiURL}/usage`} />
                        </CardContent>
                    )}
                    {tokens.length === 0 ? (
                        <EmptyState
                            icon={KeyRound}
                            title="No API tokens"
                            description="Create one to pull usage and sessions into another tool."
                        />
                    ) : (
                        <Table>
                            <TableHeader>
                                <TableRow className="hover:bg-transparent">
                                    <TableHead>Name</TableHead>
                                    <TableHead>Reads</TableHead>
                                    <TableHead>Last used</TableHead>
                                    <TableHead>Expires</TableHead>
                                    <TableHead />
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {tokens.map((t) => {
                                    const expired = !!t.expires_at && new Date(t.expires_at).getTime() <= Date.now();
                                    return (
                                        <TableRow key={t.id}>
                                            <TableCell className="max-w-56">
                                                <span className="block truncate font-medium">{t.name}</span>
                                                <span className="block truncate text-xs text-muted-foreground">
                                                    {t.organization}
                                                </span>
                                            </TableCell>
                                            <TableCell className="text-muted-foreground">
                                                {t.scopes.includes('transcripts:read')
                                                    ? 'Usage and conversations'
                                                    : 'Usage'}
                                            </TableCell>
                                            <TableCell className="text-muted-foreground">
                                                {t.last_used_at ? formatRelativeTime(t.last_used_at) : 'Never'}
                                            </TableCell>
                                            <TableCell
                                                className={expired ? 'text-destructive' : 'text-muted-foreground'}
                                            >
                                                {expired
                                                    ? 'Expired'
                                                    : t.expires_at
                                                      ? new Date(t.expires_at).toLocaleDateString()
                                                      : 'Never'}
                                            </TableCell>
                                            <TableCell className="text-right">
                                                <Button variant="ghost" size="sm" onClick={() => setRevoking(t)}>
                                                    Revoke
                                                </Button>
                                            </TableCell>
                                        </TableRow>
                                    );
                                })}
                            </TableBody>
                        </Table>
                    )}
                </Card>
            </div>

            <OtherDevicesDialog hasPassword={hasPassword} open={signingOut} onOpenChange={setSigningOut} />
            <CreateTokenDialog
                organization={organization?.name ?? 'your organization'}
                open={creating}
                onOpenChange={setCreating}
            />
            <Dialog open={!!revoking} onOpenChange={(open) => !open && setRevoking(null)}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>Revoke {revoking?.name}</DialogTitle>
                        <DialogDescription>
                            Anything using this token stops working right away. This can&apos;t be undone.
                        </DialogDescription>
                    </DialogHeader>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setRevoking(null)}>
                            Cancel
                        </Button>
                        <Button
                            variant="destructive"
                            onClick={() =>
                                router.delete(`/account/tokens/${revoking?.id}`, {
                                    preserveScroll: true,
                                    onFinish: () => setRevoking(null),
                                })
                            }
                        >
                            Revoke token
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </AppLayout>
    );
}
