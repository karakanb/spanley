import { Link, useForm } from '@inertiajs/react';
import { CircleX } from 'lucide-react';
import * as React from 'react';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import AuthLayout, { FieldError } from '@/layouts/AuthLayout';
import type { OrganizationInvitation } from '@/types';

export default function AcceptInvite({
    invitation,
    expired,
    signedIn,
    mustLogin,
    needsCode,
    wrongAccount,
}: {
    invitation: OrganizationInvitation;
    expired: boolean;
    signedIn: boolean;
    mustLogin: boolean;
    needsCode: boolean;
    wrongAccount: boolean;
}) {
    const form = useForm({
        name: '',
        code: '',
        password: '',
    });

    const request = useForm({ code: '' });
    const [sent, setSent] = React.useState(false);
    const submit = (e: React.FormEvent) => {
        e.preventDefault();
        form.post(`/invitations/${invitation.token}/accept`);
    };

    const orgName = invitation.organization?.name ?? 'Spanley';

    return (
        <AuthLayout
            title="Accept invitation"
            heading={`Join ${orgName}`}
            description={
                <>
                    <span className="text-foreground">{invitation.email}</span> was invited as{' '}
                    <span className="text-foreground capitalize">{invitation.role}</span>.
                </>
            }
        >
            {expired ? (
                <div className="grid gap-4">
                    <Alert variant="destructive">
                        <CircleX />
                        <AlertTitle>Invitation unavailable</AlertTitle>
                        <AlertDescription>
                            This link has expired or was already used. Ask an administrator for a new invitation.
                        </AlertDescription>
                    </Alert>
                    <Button asChild variant="outline">
                        <Link href="/login">Go to sign in</Link>
                    </Button>
                </div>
            ) : wrongAccount ? (
                <Link href="/logout" method="post" as="button">
                    Sign out and reopen this invitation with the invited account.
                </Link>
            ) : mustLogin ? (
                <Link href="/login" className="underline">
                    Sign in first, then reopen this invitation.
                </Link>
            ) : (
                <Card className="py-6">
                    <CardContent>
                        <form onSubmit={submit} className="grid gap-4">
                            {!signedIn && (
                                <>
                                    <div className="grid gap-2">
                                        <Label htmlFor="name">Full name</Label>
                                        <Input
                                            id="name"
                                            autoComplete="name"
                                            value={form.data.name}
                                            onChange={(e) => form.setData('name', e.target.value)}
                                            required
                                        />
                                    </div>
                                    <div className="grid gap-2">
                                        <Label htmlFor="password">Password</Label>
                                        <Input
                                            id="password"
                                            type="password"
                                            autoComplete="new-password"
                                            placeholder="At least 8 characters"
                                            value={form.data.password}
                                            onChange={(e) => form.setData('password', e.target.value)}
                                            aria-invalid={!!form.errors.password}
                                            required
                                        />
                                        <FieldError message={form.errors.password} />
                                    </div>
                                </>
                            )}
                            {needsCode && (
                                <>
                                    <Label htmlFor="code">Email verification code</Label>
                                    <Button
                                        type="button"
                                        variant="outline"
                                        disabled={request.processing}
                                        onClick={() =>
                                            request.post(`/invitations/${invitation.token}/code`, {
                                                preserveState: true,
                                                onSuccess: () => setSent(true),
                                            })
                                        }
                                    >
                                        {sent ? 'Send another code' : 'Email me a code'}
                                    </Button>
                                    {sent && (
                                        <p className="text-sm">Check your inbox. Your code expires in 15 minutes.</p>
                                    )}
                                    <Input
                                        id="code"
                                        required
                                        autoComplete="one-time-code"
                                        value={form.data.code}
                                        onChange={(e) => form.setData('code', e.target.value)}
                                    />
                                    <FieldError message={form.errors.code ?? request.errors.code} />
                                </>
                            )}
                            <Button type="submit" className="w-full" disabled={form.processing}>
                                {form.processing ? 'Joining…' : 'Accept invitation'}
                            </Button>
                        </form>
                    </CardContent>
                </Card>
            )}
        </AuthLayout>
    );
}
