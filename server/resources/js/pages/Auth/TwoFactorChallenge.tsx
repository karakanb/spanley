import { Link, useForm } from '@inertiajs/react';
import * as React from 'react';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import AuthLayout, { FieldError } from '@/layouts/AuthLayout';

export default function TwoFactorChallenge() {
    const form = useForm({ code: '' });

    const submit = (e: React.FormEvent) => {
        e.preventDefault();
        form.post('/two-factor-challenge', { onError: () => form.reset('code') });
    };

    return (
        <AuthLayout
            title="Two-factor login"
            heading="Enter your login code"
            description="Open your authenticator app and enter the 6-digit code for Spanley. You can also use a recovery code."
            footer={
                <Link href="/login" className="font-medium text-foreground underline-offset-4 hover:underline">
                    Back to sign in
                </Link>
            }
        >
            <Card className="py-6">
                <CardContent>
                    <form onSubmit={submit} className="grid gap-4">
                        <div className="grid gap-2">
                            <Label htmlFor="code">Code</Label>
                            <Input
                                id="code"
                                autoComplete="one-time-code"
                                autoCapitalize="none"
                                spellCheck={false}
                                className="font-mono"
                                value={form.data.code}
                                onChange={(e) => form.setData('code', e.target.value)}
                                aria-invalid={!!form.errors.code}
                                autoFocus
                                required
                            />
                            <FieldError message={form.errors.code} />
                        </div>
                        <Button type="submit" className="w-full" disabled={form.processing}>
                            {form.processing ? 'Checking…' : 'Continue'}
                        </Button>
                    </form>
                </CardContent>
            </Card>
        </AuthLayout>
    );
}
