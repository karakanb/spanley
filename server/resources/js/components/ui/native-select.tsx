import { ChevronDown } from 'lucide-react';
import * as React from 'react';
import { cn } from '@/lib/utils';

export function NativeSelect({ className, children, ...props }: React.ComponentProps<'select'>) {
    return (
        <div className={cn('relative w-fit', className)}>
            <select
                data-slot="native-select"
                className="h-9 w-full min-w-0 cursor-pointer appearance-none rounded-md border border-input bg-input/30 py-1 pr-8 pl-3 text-sm shadow-xs transition-[color,box-shadow] outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 [&>option]:bg-popover"
                {...props}
            >
                {children}
            </select>
            <ChevronDown className="pointer-events-none absolute top-1/2 right-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
        </div>
    );
}
