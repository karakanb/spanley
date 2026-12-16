import { Check, Copy } from 'lucide-react';
import * as React from 'react';
import { Button, type ButtonProps } from '@/components/ui/button';
import { cn } from '@/lib/utils';

export function useCopy(timeout = 1600) {
    const [copied, setCopied] = React.useState<string | null>(null);
    const copy = React.useCallback(
        (text: string, key: string = text) => {
            void navigator.clipboard.writeText(text);
            setCopied(key);
            window.setTimeout(() => setCopied((c) => (c === key ? null : c)), timeout);
        },
        [timeout],
    );
    return { copied, copy };
}

export function CopyButton({
    value,
    label,
    className,
    variant = 'ghost',
    size = 'icon-sm',
    ...props
}: Omit<ButtonProps, 'value' | 'onClick'> & { value: string; label?: string }) {
    const { copied, copy } = useCopy();
    const done = copied !== null;
    return (
        <Button
            type="button"
            variant={variant}
            size={label ? 'sm' : size}
            className={cn(!label && 'text-muted-foreground hover:text-foreground', className)}
            onClick={() => copy(value)}
            aria-label={label ?? 'Copy to clipboard'}
            {...props}
        >
            {done ? <Check className="text-success" /> : <Copy />}
            {label && <span>{done ? 'Copied' : label}</span>}
        </Button>
    );
}

/** A single-line or multi-line command with a copy affordance. */
export function CodeBlock({ code, className }: { code: string; className?: string }) {
    return (
        <div className={cn('group relative rounded-md border bg-muted/30', className)}>
            <pre className="overflow-x-auto px-3 py-2.5 pr-11 font-mono text-xs leading-relaxed text-foreground">
                <code>{code}</code>
            </pre>
            <CopyButton value={code} className="absolute top-1.5 right-1.5 size-7" />
        </div>
    );
}
