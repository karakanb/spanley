import { router, useForm } from '@inertiajs/react';
import * as React from 'react';
import { CodeBlock, CopyButton } from '@/components/CopyButton';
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
import AppLayout from '@/layouts/AppLayout';
import { FieldError } from '@/layouts/AuthLayout';

const URL = '/account/two-factor';

function Setup({ setup }: { setup: { qr_code: string; key: string } }) {
    const form = useForm({ code: '' });

    const confirm = (e: React.FormEvent) => {
        e.preventDefault();
        form.post(`${URL}/confirm`, {
            onError: () => form.reset('code'),
            onSuccess: () => router.reload({ only: ['recoveryCodes'] }),
        });
    };

    return (
        <Card>
            <CardHeader>
                <CardTitle>Connect your authenticator app</CardTitle>
                <CardDescription>
                    Scan the code with an app such as 1Password, Google Authenticator or Authy, then enter the 6 digits
                    it shows.
                </CardDescription>
            </CardHeader>
            <CardContent className="grid items-start gap-6 sm:grid-cols-[auto_minmax(0,1fr)]">
                <img
                    src={setup.qr_code}
                    alt="QR code for your authenticator app"
                    className="size-44 rounded-md border bg-white p-2"
                />
                <div className="grid gap-5">
                    <div className="grid gap-2">
                        <Label>Can&apos;t scan it? Enter this key</Label>
                        <CodeBlock code={setup.key} />
                    </div>
                    <form onSubmit={confirm} className="grid gap-2">
                        <Label htmlFor="code">Code from the app</Label>
                        <div className="flex gap-2">
                            <Input
                                id="code"
                                inputMode="numeric"
                                autoComplete="one-time-code"
                                className="max-w-40 font-mono"
                                value={form.data.code}
                                onChange={(e) => form.setData('code', e.target.value)}
                                aria-invalid={!!form.errors.code}
                                required
                            />
                            <Button type="submit" disabled={form.processing}>
                                Turn on
                            </Button>
                        </div>
                        <FieldError message={form.errors.code} />
                    </form>
                </div>
            </CardContent>
            <CardFooter className="justify-end border-t">
                <Button variant="outline" size="sm" onClick={() => router.delete(URL)}>
                    Cancel setup
                </Button>
            </CardFooter>
        </Card>
    );
}

export default function TwoFactor({
    enabled,
    setup,
    recoveryCodesLeft,
    recoveryCodes,
}: {
    enabled: boolean;
    setup: { qr_code: string; key: string } | null;
    recoveryCodesLeft: number;
    recoveryCodes?: string[] | null;
}) {
    const [confirmOff, setConfirmOff] = React.useState(false);

    return (
        <AppLayout
            title="Two-factor login"
            subtitle="Ask for a code from your phone when someone signs in with your password."
            back={{ href: '/account', label: 'Account' }}
        >
            <div className="grid max-w-3xl gap-4">
                {!enabled && !setup && (
                    <Card>
                        <CardHeader>
                            <CardTitle>Two-factor login is off</CardTitle>
                            <CardDescription>
                                You need an authenticator app on your phone or in your password manager.
                            </CardDescription>
                            <CardAction>
                                <Button size="sm" onClick={() => router.post(URL)}>
                                    Set up
                                </Button>
                            </CardAction>
                        </CardHeader>
                    </Card>
                )}

                {!enabled && setup && <Setup setup={setup} />}

                {enabled && (
                    <>
                        <Card>
                            <CardHeader>
                                <CardTitle>Recovery codes</CardTitle>
                                <CardDescription>
                                    Each code signs you in once if you lose your phone. {recoveryCodesLeft} left. Keep
                                    them in a password manager, away from your phone.
                                </CardDescription>
                                {recoveryCodes && recoveryCodes.length > 0 && (
                                    <CardAction>
                                        <CopyButton
                                            value={recoveryCodes.join('\n')}
                                            label="Copy all"
                                            variant="outline"
                                        />
                                    </CardAction>
                                )}
                            </CardHeader>
                            {recoveryCodes && recoveryCodes.length > 0 && (
                                <CardContent>
                                    <ul className="grid gap-x-6 gap-y-1.5 rounded-md border bg-muted/30 p-4 font-mono text-sm sm:grid-cols-2">
                                        {recoveryCodes.map((code) => (
                                            <li key={code}>{code}</li>
                                        ))}
                                    </ul>
                                </CardContent>
                            )}
                            <CardFooter className="justify-end gap-2 border-t">
                                <Button
                                    variant="outline"
                                    size="sm"
                                    onClick={() =>
                                        router.post(
                                            `${URL}/recovery-codes`,
                                            {},
                                            { onSuccess: () => router.reload({ only: ['recoveryCodes'] }) },
                                        )
                                    }
                                >
                                    Replace codes
                                </Button>
                                {!recoveryCodes && (
                                    <Button size="sm" onClick={() => router.reload({ only: ['recoveryCodes'] })}>
                                        Show codes
                                    </Button>
                                )}
                            </CardFooter>
                        </Card>

                        <Card>
                            <CardHeader>
                                <CardTitle className="flex items-center gap-2">
                                    Authenticator app <Badge variant="success">On</Badge>
                                </CardTitle>
                                <CardDescription>
                                    To move to a new phone, turn two-factor login off and set it up again.
                                </CardDescription>
                                <CardAction>
                                    <Button variant="outline" size="sm" onClick={() => setConfirmOff(true)}>
                                        Turn off
                                    </Button>
                                </CardAction>
                            </CardHeader>
                        </Card>
                    </>
                )}
            </div>

            <Dialog open={confirmOff} onOpenChange={setConfirmOff}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>Turn off two-factor login</DialogTitle>
                        <DialogDescription>
                            Your password alone will be enough to sign in. Your recovery codes stop working and your
                            other devices are signed out.
                        </DialogDescription>
                    </DialogHeader>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setConfirmOff(false)}>
                            Cancel
                        </Button>
                        <Button variant="destructive" onClick={() => router.delete(URL)}>
                            Turn off
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </AppLayout>
    );
}
