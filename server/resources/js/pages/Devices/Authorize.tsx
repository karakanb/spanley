import { useForm } from '@inertiajs/react';
import * as React from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect } from '@/components/ui/native-select';
import AppLayout from '@/layouts/AppLayout';
import type { OrgMembership } from '@/types';

interface PendingDevice {
    user_code: string;
    hostname: string;
    os: string;
    arch: string;
    os_username: string;
    daemon_version: string;
    requested_scopes: string[];
}

function DetailRow({ label, children }: { label: string; children: React.ReactNode }) {
    return (
        <div className="flex items-center justify-between gap-4 px-4 py-2.5">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="min-w-0 truncate text-right">{children}</dd>
        </div>
    );
}

export default function DeviceAuthorize({
    initialCode,
    pendingDevice,
    organizations,
}: {
    initialCode: string;
    pendingDevice: PendingDevice | null;
    organizations: OrgMembership[];
}) {
    const form = useForm({
        user_code: initialCode || '',
        organization_id: organizations[0]?.organization.id ?? 0,
        scopes: pendingDevice?.requested_scopes ?? ['ingest:write', 'config:read', 'command:exec'],
        decision: 'approve',
    });

    const submitDecision = (decision: 'approve' | 'deny') => {
        form.transform((data) => ({ ...data, decision }));
        form.post('/device');
    };

    return (
        <AppLayout title="Authorize device" subtitle="Approve a sign-in request from the Spanley CLI.">
            <div className="mx-auto w-full max-w-md">
                <Card>
                    <CardHeader>
                        <CardTitle>Device code</CardTitle>
                        <CardDescription>Enter the code shown in your terminal.</CardDescription>
                    </CardHeader>
                    <CardContent className="grid gap-6">
                        <div className="grid gap-2">
                            <Label htmlFor="user_code" className="sr-only">
                                Device code
                            </Label>
                            <Input
                                id="user_code"
                                value={form.data.user_code}
                                onChange={(e) => form.setData('user_code', e.target.value.toUpperCase())}
                                placeholder="ABCD-1234"
                                autoComplete="off"
                                spellCheck={false}
                                className="h-11 text-center font-mono text-lg tracking-widest uppercase"
                            />
                            {form.errors.user_code && (
                                <p className="text-sm text-destructive">{form.errors.user_code}</p>
                            )}
                        </div>

                        {pendingDevice && (
                            <div className="grid gap-2">
                                <p className="text-sm font-medium">Requested by</p>
                                <dl className="divide-y rounded-lg border text-sm">
                                    <DetailRow label="Hostname">
                                        <span className="font-mono text-xs">{pendingDevice.hostname}</span>
                                    </DetailRow>
                                    <DetailRow label="Platform">
                                        <span className="font-mono text-xs">
                                            {pendingDevice.os}/{pendingDevice.arch}
                                        </span>
                                    </DetailRow>
                                    <DetailRow label="OS user">
                                        {pendingDevice.os_username ? (
                                            <span className="font-mono text-xs">{pendingDevice.os_username}</span>
                                        ) : (
                                            <span className="text-muted-foreground">—</span>
                                        )}
                                    </DetailRow>
                                    <DetailRow label="Daemon version">
                                        <span className="font-mono text-xs">v{pendingDevice.daemon_version}</span>
                                    </DetailRow>
                                    <div className="grid gap-2 px-4 py-2.5">
                                        <dt className="text-muted-foreground">Scopes</dt>
                                        <dd className="flex flex-wrap gap-1">
                                            {pendingDevice.requested_scopes.map((sc) => (
                                                <Badge key={sc} variant="muted" className="font-mono">
                                                    {sc}
                                                </Badge>
                                            ))}
                                        </dd>
                                    </div>
                                </dl>
                            </div>
                        )}

                        {organizations.length > 0 && (
                            <div className="grid gap-2">
                                <Label htmlFor="org_select">Organization</Label>
                                <NativeSelect
                                    id="org_select"
                                    className="w-full"
                                    value={form.data.organization_id}
                                    onChange={(e) => form.setData('organization_id', Number(e.target.value))}
                                >
                                    {organizations.map((m) => (
                                        <option key={m.organization.id} value={m.organization.id}>
                                            {m.organization.name} ({m.role})
                                        </option>
                                    ))}
                                </NativeSelect>
                            </div>
                        )}
                    </CardContent>
                    <CardFooter className="justify-end gap-2 border-t">
                        <Button
                            type="button"
                            variant="outline"
                            disabled={form.processing}
                            onClick={() => submitDecision('deny')}
                        >
                            Deny
                        </Button>
                        <Button
                            type="button"
                            disabled={form.processing || !form.data.user_code}
                            onClick={() => submitDecision('approve')}
                        >
                            Approve
                        </Button>
                    </CardFooter>
                </Card>
            </div>
        </AppLayout>
    );
}
