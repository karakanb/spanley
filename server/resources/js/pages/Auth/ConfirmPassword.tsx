import { Link, useForm } from '@inertiajs/react';
import * as React from 'react';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import AuthLayout, { FieldError } from '@/layouts/AuthLayout';

export default function ConfirmPassword() {
    const form = useForm({ password: '' });

    const submit = (e: React.FormEvent) => {
        e.preventDefault();
        form.post('/confirm-password', { onError: () => form.reset('password') });
    };

    return (
        <AuthLayout
            title="Confirm password"
            heading="Confirm your password"
            description="Enter your password to change how you sign in."
            footer={
                <Link href="/account" className="font-medium text-foreground underline-offset-4 hover:underline">
                    Back to your account
                </Link>
            }
        >
            <Card className="py-6">
                <CardContent>
                    <form onSubmit={submit} className="grid gap-4">
                        <div className="grid gap-2">
                            <Label htmlFor="password">Password</Label>
                            <Input
                                id="password"
                                type="password"
                                autoComplete="current-password"
                                value={form.data.password}
                                onChange={(e) => form.setData('password', e.target.value)}
                                aria-invalid={!!form.errors.password}
                                autoFocus
                                required
                            />
                            <FieldError message={form.errors.password} />
                        </div>
                        <Button type="submit" className="w-full" disabled={form.processing}>
                            {form.processing ? 'Checking…' : 'Confirm'}
                        </Button>
                    </form>
                </CardContent>
            </Card>
        </AuthLayout>
    );
}
