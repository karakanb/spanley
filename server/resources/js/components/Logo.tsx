import { cn } from '@/lib/utils';

export function Logo({ className }: { className?: string }) {
    return (
        <div
            className={cn(
                'flex size-7 shrink-0 items-center justify-center rounded-md bg-primary text-primary-foreground',
                className,
            )}
        >
            <svg viewBox="0 0 16 16" className="size-4" fill="none" aria-hidden>
                <path
                    d="M2 11.5 5.5 7l3 3L14 4"
                    stroke="currentColor"
                    strokeWidth="1.75"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                />
            </svg>
        </div>
    );
}
