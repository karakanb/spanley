import { cn } from '@/lib/utils';

export function Logo({ className }: { className?: string }) {
    return (
        <svg viewBox="0 0 66 66" className={cn('size-7 shrink-0', className)} aria-hidden>
            <rect width="66" height="66" rx="14.52" fill="#063935" />
            <g fill="#67ECD0" transform="translate(9 18)">
                <rect x="7" y="0" width="41" height="6" rx="1.8" />
                <rect x="0" y="8" width="30" height="6" rx="1.8" />
                <rect x="18" y="16" width="30" height="6" rx="1.8" />
                <rect x="0" y="24" width="41" height="6" rx="1.8" />
            </g>
        </svg>
    );
}
