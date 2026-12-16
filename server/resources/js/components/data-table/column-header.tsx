import { ArrowDown, ArrowUp, ChevronsUpDown } from 'lucide-react';
import { cn } from '@/lib/utils';

export type SortDir = 'asc' | 'desc';

export function DataTableColumnHeader({
    title,
    sortKey,
    activeSort,
    activeDir,
    onSort,
    align = 'left',
}: {
    title: string;
    sortKey?: string;
    activeSort: string;
    activeDir: SortDir;
    onSort: (key: string, dir: SortDir) => void;
    align?: 'left' | 'right';
}) {
    if (!sortKey) return <span>{title}</span>;
    const active = activeSort === sortKey;
    // First click sorts descending (largest / newest first), which is what people usually want.
    const next: SortDir = active && activeDir === 'desc' ? 'asc' : 'desc';
    const Icon = !active ? ChevronsUpDown : activeDir === 'asc' ? ArrowUp : ArrowDown;
    return (
        <button
            type="button"
            onClick={() => onSort(sortKey, next)}
            aria-sort={active ? (activeDir === 'asc' ? 'ascending' : 'descending') : 'none'}
            className={cn(
                '-mx-1.5 inline-flex cursor-pointer items-center gap-1 rounded px-1.5 py-1 transition-colors hover:bg-accent hover:text-foreground',
                active && 'text-foreground',
                align === 'right' && 'flex-row-reverse',
            )}
        >
            {title}
            <Icon className={cn('size-3.5', !active && 'opacity-40')} />
        </button>
    );
}
