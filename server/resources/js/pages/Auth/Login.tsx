import { Link, useForm } from '@inertiajs/react';
import * as React from 'react';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import AuthLayout, { FieldError } from '@/layouts/AuthLayout';

function GoogleIcon() {
    return (
        <svg viewBox="0 0 24 24" className="size-4" aria-hidden>
            <path
                fill="currentColor"
                d="M12.48 10.92v3.28h7.84c-.24 1.84-.853 3.187-1.787 4.133-1.147 1.147-2.933 2.4-6.053 2.4-4.827 0-8.6-3.893-8.6-8.72s3.773-8.72 8.6-8.72c2.6 0 4.507 1.027 5.907 2.347l2.307-2.307C18.747 1.44 16.133 0 12.48 0 5.867 0 .307 5.387.307 12s5.56 12 12.173 12c3.573 0 6.267-1.173 8.373-3.36 2.16-2.16 2.84-5.213 2.84-7.667 0-.76-.053-1.467-.173-2.053H12.48z"
            />
        </svg>
    );
}

export default function Login({
    googleEnabled,
    multiTenant,
    canRegister,
}: {
    canRegister: boolean;
    googleEnabled: boolean;
    multiTenant: boolean;
}) {
    const form = useForm({
        email: '',
        password: '',
        remember: true,
    });

    const submit = (e: React.FormEvent) => {
        e.preventDefault();
        form.post('/login');
    };

    return (
        <AuthLayout
            title="Sign in"
            heading="Sign in to Spanley"
            description={multiTenant ? 'Use your work account to continue.' : 'Sign in to your self-hosted workspace.'}
            footer={
                canRegister ? (
                    <>
                        Don&apos;t have an account?{' '}
                        <Link
                            href="/register"
                            className="font-medium text-foreground underline-offset-4 hover:underline"
                        >
                            Create a workspace
                        </Link>
                    </>
                ) : (
                    'Ask your administrator for an invitation to join.'
                )
            }
        >
            <Card className="py-6">
                <CardContent className="grid gap-6">
                    {googleEnabled && (
                        <>
                            <Button asChild variant="outline" className="w-full">
                                <a href="/auth/google/redirect">
                                    <GoogleIcon />
                                    Continue with Google
                                </a>
                            </Button>
                            <div className="relative text-center text-xs text-muted-foreground after:absolute after:inset-0 after:top-1/2 after:z-0 after:border-t">
                                <span className="relative z-10 bg-card px-2">or continue with email</span>
                            </div>
                        </>
                    )}

                    <form onSubmit={submit} className="grid gap-4">
                        <div className="grid gap-2">
                            <Label htmlFor="email">Email</Label>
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

                        <div className="grid gap-2">
                            <Label htmlFor="password">Password</Label>
                            <Input
                                id="password"
                                type="password"
                                autoComplete="current-password"
                                value={form.data.password}
                                onChange={(e) => form.setData('password', e.target.value)}
                                aria-invalid={!!form.errors.password}
                                required
                            />
                            <FieldError message={form.errors.password} />
                        </div>

                        <div className="flex items-center justify-between">
                            <Label htmlFor="remember" className="font-normal text-muted-foreground">
                                <Checkbox
                                    id="remember"
                                    checked={form.data.remember}
                                    onCheckedChange={(v) => form.setData('remember', v === true)}
                                />
                                Remember me
                            </Label>
                        </div>

                        <Button type="submit" className="w-full" disabled={form.processing}>
                            {form.processing ? 'Signing in…' : 'Sign in'}
                        </Button>
                    </form>
                </CardContent>
            </Card>
        </AuthLayout>
    );
}
