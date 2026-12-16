import { Link, useForm } from '@inertiajs/react';
import * as React from 'react';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import AuthLayout, { FieldError } from '@/layouts/AuthLayout';

export default function Register({
    needsOrgName,
    requireToken,
}: {
    googleEnabled: boolean;
    multiTenant: boolean;
    needsOrgName: boolean;
    requireToken: boolean;
}) {
    const form = useForm({
        bootstrap_token: '',
        name: '',
        email: '',
        organization_name: '',
        password: '',
        password_confirmation: '',
    });

    const submit = (e: React.FormEvent) => {
        e.preventDefault();
        form.post('/register');
    };

    return (
        <AuthLayout
            title="Create workspace"
            heading="Create your workspace"
            description="Set up an admin account to start collecting traces."
            footer={
                <>
                    Already have an account?{' '}
                    <Link href="/login" className="font-medium text-foreground underline-offset-4 hover:underline">
                        Sign in
                    </Link>
                </>
            }
        >
            <Card className="py-6">
                <CardContent>
                    <form onSubmit={submit} className="grid gap-4">
                        {requireToken && (
                            <div className="grid gap-2">
                                <Label htmlFor="bootstrap">Server setup token</Label>
                                <Input
                                    type="password"
                                    required
                                    id="bootstrap"
                                    value={form.data.bootstrap_token}
                                    onChange={(e) => form.setData('bootstrap_token', e.target.value)}
                                />
                                <FieldError message={form.errors.bootstrap_token} />
                            </div>
                        )}
                        <div className="grid gap-2">
                            <Label htmlFor="name">Full name</Label>
                            <Input
                                id="name"
                                autoComplete="name"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                aria-invalid={!!form.errors.name}
                                required
                            />
                            <FieldError message={form.errors.name} />
                        </div>

                        <div className="grid gap-2">
                            <Label htmlFor="email">Work email</Label>
                            <Input
                                id="email"
                                type="email"
                                autoComplete="email"
                                placeholder="you@company.com"
                                value={form.data.email}
                                onChange={(e) => form.setData('email', e.target.value)}
                                aria-invalid={!!form.errors.email}
                                required
                            />
                            <FieldError message={form.errors.email} />
                        </div>

                        {needsOrgName && (
                            <div className="grid gap-2">
                                <Label htmlFor="org">Organization</Label>
                                <Input
                                    id="org"
                                    placeholder="Acme Inc."
                                    value={form.data.organization_name}
                                    onChange={(e) => form.setData('organization_name', e.target.value)}
                                />
                            </div>
                        )}

                        <div className="grid grid-cols-2 gap-3">
                            <div className="grid gap-2">
                                <Label htmlFor="password">Password</Label>
                                <Input
                                    id="password"
                                    type="password"
                                    autoComplete="new-password"
                                    value={form.data.password}
                                    onChange={(e) => form.setData('password', e.target.value)}
                                    aria-invalid={!!form.errors.password}
                                    required
                                />
                            </div>
                            <div className="grid gap-2">
                                <Label htmlFor="password_confirmation">Confirm</Label>
                                <Input
                                    id="password_confirmation"
                                    type="password"
                                    autoComplete="new-password"
                                    value={form.data.password_confirmation}
                                    onChange={(e) => form.setData('password_confirmation', e.target.value)}
                                    required
                                />
                            </div>
                        </div>
                        <FieldError message={form.errors.password} />

                        <Button type="submit" className="mt-2 w-full" disabled={form.processing}>
                            {form.processing ? 'Creating workspace…' : 'Create workspace'}
                        </Button>
                    </form>
                </CardContent>
            </Card>
        </AuthLayout>
    );
}
