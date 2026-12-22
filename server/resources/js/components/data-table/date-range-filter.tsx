import { CalendarDays } from 'lucide-react';
import * as React from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Separator } from '@/components/ui/separator';

const isoDay = (d: Date) => {
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};

const PRESETS = [
    { label: 'Today', days: 0 },
    { label: 'Last 7 days', days: 6 },
    { label: 'Last 30 days', days: 29 },
    { label: 'Last 90 days', days: 89 },
];

function describe(from: string, to: string): string {
    const fmt = (v: string) =>
        new Date(`${v}T00:00:00`).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
    const today = isoDay(new Date());
    if (from && (!to || to === today)) {
        const preset = PRESETS.find((p) => {
            const d = new Date();
            d.setDate(d.getDate() - p.days);
            return isoDay(d) === from;
        });
        if (preset) return preset.label;
    }
    if (from && to) return `${fmt(from)} – ${fmt(to)}`;
    if (from) return `Since ${fmt(from)}`;
    return `Until ${fmt(to)}`;
}

export function DataTableDateRangeFilter({
    title = 'Date',
    from,
    to,
    onChange,
    presets = true,
}: {
    title?: string;
    from: string;
    to: string;
    onChange: (range: { from: string; to: string }) => void;
    /** Turn off where the page has its own shortcuts for common ranges. */
    presets?: boolean;
}) {
    const [open, setOpen] = React.useState(false);
    const [draft, setDraft] = React.useState({ from, to });
    React.useEffect(() => setDraft({ from, to }), [from, to]);
    const active = !!(from || to);

    const applyPreset = (days: number) => {
        const start = new Date();
        start.setDate(start.getDate() - days);
        onChange({ from: isoDay(start), to: '' });
        setOpen(false);
    };

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <Button variant="outline" size="sm" className="h-8 border-dashed">
                    <CalendarDays />
                    {title}
                    {active && (
                        <>
                            <Separator orientation="vertical" className="mx-0.5 h-4" />
                            <Badge variant="secondary" className="rounded-sm px-1 font-normal">
                                {describe(from, to)}
                            </Badge>
                        </>
                    )}
                </Button>
            </PopoverTrigger>
            <PopoverContent className="w-72 p-0" align="start">
                {presets && (
                    <>
                        <div className="grid p-1">
                            {PRESETS.map((p) => (
                                <button
                                    key={p.label}
                                    type="button"
                                    onClick={() => applyPreset(p.days)}
                                    className="cursor-pointer rounded-sm px-2 py-1.5 text-left text-sm hover:bg-accent"
                                >
                                    {p.label}
                                </button>
                            ))}
                        </div>
                        <Separator />
                    </>
                )}
                <form
                    className="grid gap-3 p-3"
                    onSubmit={(e) => {
                        e.preventDefault();
                        onChange(draft);
                        setOpen(false);
                    }}
                >
                    <div className="grid grid-cols-2 gap-2">
                        <div className="grid gap-1.5">
                            <Label htmlFor="range-from" className="text-xs text-muted-foreground">
                                From
                            </Label>
                            <Input
                                id="range-from"
                                type="date"
                                className="h-8 text-xs"
                                value={draft.from}
                                max={draft.to || undefined}
                                onChange={(e) => setDraft((d) => ({ ...d, from: e.target.value }))}
                            />
                        </div>
                        <div className="grid gap-1.5">
                            <Label htmlFor="range-to" className="text-xs text-muted-foreground">
                                To
                            </Label>
                            <Input
                                id="range-to"
                                type="date"
                                className="h-8 text-xs"
                                value={draft.to}
                                min={draft.from || undefined}
                                onChange={(e) => setDraft((d) => ({ ...d, to: e.target.value }))}
                            />
                        </div>
                    </div>
                    <div className="flex justify-between gap-2">
                        <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            disabled={!active}
                            onClick={() => {
                                onChange({ from: '', to: '' });
                                setOpen(false);
                            }}
                        >
                            Clear
                        </Button>
                        <Button type="submit" size="sm">
                            Apply
                        </Button>
                    </div>
                </form>
            </PopoverContent>
        </Popover>
    );
}
