import * as React from 'react';
import { Card } from '@/components/ui/card';
import { cn } from '@/lib/utils';

export function StatCard({
    label,
    value,
    hint,
    icon: Icon,
    className,
}: {
    label: string;
    value: React.ReactNode;
    hint?: React.ReactNode;
    icon?: React.ComponentType<{ className?: string }>;
    className?: string;
}) {
    return (
        <Card className={cn('gap-0 py-5', className)}>
            <div className="flex items-center justify-between px-5">
                <span className="text-sm text-muted-foreground">{label}</span>
                {Icon && <Icon className="size-4 text-muted-foreground" />}
            </div>
            <div className="mt-2 px-5 text-2xl font-semibold tracking-tight tabular-nums">{value}</div>
            {hint && <div className="mt-1 px-5 text-xs text-muted-foreground">{hint}</div>}
        </Card>
    );
}
