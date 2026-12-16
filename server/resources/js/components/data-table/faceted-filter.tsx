import { Check, PlusCircle } from 'lucide-react';
import * as React from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
    Command,
    CommandEmpty,
    CommandGroup,
    CommandInput,
    CommandItem,
    CommandList,
    CommandSeparator,
} from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Separator } from '@/components/ui/separator';
import { cn } from '@/lib/utils';

export interface FacetOption {
    value: string;
    label: string;
    /** Optional leading visual: a colored dot, avatar, icon… */
    icon?: React.ReactNode;
    hint?: string;
}

export function DataTableFacetedFilter({
    title,
    options,
    selected,
    onChange,
}: {
    title: string;
    options: FacetOption[];
    selected: string[];
    onChange: (values: string[]) => void;
}) {
    const set = new Set(selected);
    const toggle = (value: string) => {
        const next = new Set(set);
        if (next.has(value)) next.delete(value);
        else next.add(value);
        onChange([...next]);
    };
    const selectedOptions = options.filter((o) => set.has(o.value));

    return (
        <Popover>
            <PopoverTrigger asChild>
                <Button variant="outline" size="sm" className="h-8 border-dashed">
                    <PlusCircle />
                    {title}
                    {set.size > 0 && (
                        <>
                            <Separator orientation="vertical" className="mx-0.5 h-4" />
                            <Badge variant="secondary" className="rounded-sm px-1 font-normal lg:hidden">
                                {set.size}
                            </Badge>
                            <div className="hidden gap-1 lg:flex">
                                {set.size > 2 ? (
                                    <Badge variant="secondary" className="rounded-sm px-1 font-normal">
                                        {set.size} selected
                                    </Badge>
                                ) : (
                                    selectedOptions.map((o) => (
                                        <Badge
                                            key={o.value}
                                            variant="secondary"
                                            className="max-w-40 rounded-sm px-1 font-normal"
                                        >
                                            <span className="truncate">{o.label}</span>
                                        </Badge>
                                    ))
                                )}
                            </div>
                        </>
                    )}
                </Button>
            </PopoverTrigger>
            <PopoverContent className="w-64 p-0" align="start">
                <Command>
                    {options.length > 6 && <CommandInput placeholder={title} />}
                    <CommandList>
                        <CommandEmpty>No results.</CommandEmpty>
                        <CommandGroup>
                            {options.map((o) => {
                                const isSelected = set.has(o.value);
                                return (
                                    <CommandItem
                                        key={o.value}
                                        value={`${o.label} ${o.value}`}
                                        onSelect={() => toggle(o.value)}
                                    >
                                        <div
                                            className={cn(
                                                'flex size-4 items-center justify-center rounded-[4px] border border-input',
                                                isSelected && 'border-primary bg-primary text-primary-foreground',
                                            )}
                                        >
                                            <Check
                                                className={cn('size-3.5 text-current', !isSelected && 'invisible')}
                                            />
                                        </div>
                                        {o.icon}
                                        <span className="truncate">{o.label}</span>
                                        {o.hint && (
                                            <span className="ml-auto truncate pl-2 text-xs text-muted-foreground">
                                                {o.hint}
                                            </span>
                                        )}
                                    </CommandItem>
                                );
                            })}
                        </CommandGroup>
                        {set.size > 0 && (
                            <>
                                <CommandSeparator />
                                <CommandGroup>
                                    <CommandItem onSelect={() => onChange([])} className="justify-center text-center">
                                        Clear filter
                                    </CommandItem>
                                </CommandGroup>
                            </>
                        )}
                    </CommandList>
                </Command>
            </PopoverContent>
        </Popover>
    );
}
