import { Head } from '@inertiajs/react';
import * as React from 'react';
import { Logo } from '@/components/Logo';

export default function AuthLayout({
    title,
    heading,
    description,
    footer,
    children,
}: {
    title: string;
    heading: React.ReactNode;
    description?: React.ReactNode;
    footer?: React.ReactNode;
    children: React.ReactNode;
}) {
    return (
        <div className="flex min-h-screen flex-col items-center justify-center bg-background px-4 py-12">
            <Head title={`${title} · Spanley`} />
            <div className="w-full max-w-sm">
                <div className="mb-8 flex flex-col items-center gap-4 text-center">
                    <Logo className="size-8" />
                    <div className="space-y-1.5">
                        <h1 className="text-xl font-semibold tracking-tight">{heading}</h1>
                        {description && <p className="text-sm text-muted-foreground">{description}</p>}
                    </div>
                </div>
                {children}
                {footer && <div className="mt-6 text-center text-sm text-muted-foreground">{footer}</div>}
            </div>
        </div>
    );
}

export function FieldError({ message }: { message?: string }) {
    if (!message) return null;
    return <p className="text-sm text-destructive">{message}</p>;
}
