import { Settings2 } from 'lucide-react';
import * as React from 'react';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuCheckboxItem,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';

export interface ToggleableColumn {
    id: string;
    label: string;
    /** Columns that can't be hidden (e.g. the primary identifier). */
    required?: boolean;
}

/** Column visibility persisted per table in localStorage. */
export function useColumnVisibility(storageKey: string, columns: { id: string; defaultHidden?: boolean }[]) {
    const [defaults] = React.useState(
        () => Object.fromEntries(columns.map((c) => [c.id, !c.defaultHidden])) as Record<string, boolean>,
    );
    const [visible, setVisible] = React.useState<Record<string, boolean>>(() => {
        if (typeof window === 'undefined') return defaults;
        try {
            const saved = JSON.parse(window.localStorage.getItem(storageKey) ?? 'null') as Record<
                string,
                boolean
            > | null;
            return saved ? { ...defaults, ...saved } : defaults;
        } catch {
            return defaults;
        }
    });
    const update = React.useCallback(
        (next: Record<string, boolean>) => {
            setVisible(next);
            try {
                window.localStorage.setItem(storageKey, JSON.stringify(next));
            } catch {
                // Storage can be unavailable (private mode); visibility still works for this page view.
            }
        },
        [storageKey],
    );
    return {
        isVisible: (id: string) => visible[id] !== false,
        setColumn: (id: string, value: boolean) => update({ ...visible, [id]: value }),
        reset: () => update(defaults),
    };
}

export function DataTableViewOptions({
    columns,
    isVisible,
    setColumn,
    reset,
}: {
    columns: ToggleableColumn[];
    isVisible: (id: string) => boolean;
    setColumn: (id: string, value: boolean) => void;
    reset: () => void;
}) {
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button variant="outline" size="sm" className="h-8">
                    <Settings2 />
                    Columns
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-52">
                <DropdownMenuLabel>Visible columns</DropdownMenuLabel>
                <DropdownMenuSeparator />
                {columns.map((c) => (
                    <DropdownMenuCheckboxItem
                        key={c.id}
                        checked={isVisible(c.id)}
                        disabled={c.required}
                        onCheckedChange={(v) => setColumn(c.id, v === true)}
                        onSelect={(e) => e.preventDefault()}
                    >
                        {c.label}
                    </DropdownMenuCheckboxItem>
                ))}
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={reset}>Reset to default</DropdownMenuItem>
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
