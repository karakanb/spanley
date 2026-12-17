import { Head, Link } from '@inertiajs/react';
import { Button } from '@/components/ui/button';

const TITLES: Record<number, string> = {
    403: 'Access denied',
    404: 'Page not found',
    419: 'Session expired',
    500: 'Server error',
    503: 'Service unavailable',
};

export default function ErrorPage({ status, message }: { status: number; message?: string }) {
    return (
        <div className="flex min-h-screen flex-col items-center justify-center bg-background p-6 text-center">
            <Head title={`${status} · Spanley`} />
            <p className="font-mono text-sm text-muted-foreground">{status}</p>
            <h1 className="mt-2 text-2xl font-semibold tracking-tight">{TITLES[status] ?? 'Something went wrong'}</h1>
            <p className="mt-2 max-w-md text-sm text-muted-foreground">
                {message || 'This page could not be loaded, or you don’t have permission to view it.'}
            </p>
            <Button asChild variant="outline" className="mt-6">
                <Link href="/dashboard">Back to overview</Link>
            </Button>
        </div>
    );
}
