import { cn, getAgentMeta } from '@/lib/utils';

/** A color dot in the agent's chart slot: use it where it keys a chart series. */
export function AgentDot({ agentType, className }: { agentType: string; className?: string }) {
    const meta = getAgentMeta(agentType);
    return (
        <span
            aria-hidden
            className={cn('inline-block size-2 shrink-0 rounded-full', className)}
            style={{ backgroundColor: meta.color }}
        />
    );
}

/**
 * The agent's brand mark, falling back to its dot. Rendered as an image so the SVGs' internal gradient and mask
 * ids can't collide when many logos share a page.
 */
export function AgentLogo({ agentType, className }: { agentType: string; className?: string }) {
    const meta = getAgentMeta(agentType);
    if (!meta.logo) return <AgentDot agentType={agentType} className={className} />;
    return (
        <img
            src={meta.logo}
            alt=""
            aria-hidden
            draggable={false}
            className={cn('inline-block size-4 shrink-0 rounded-[3px] object-contain', className)}
        />
    );
}

export function AgentBadge({ agentType, className }: { agentType: string; className?: string }) {
    const meta = getAgentMeta(agentType);
    return (
        <span
            className={cn(
                'inline-flex items-center gap-1.5 rounded-md border bg-muted/40 px-2 py-0.5 text-xs font-medium whitespace-nowrap text-foreground',
                className,
            )}
        >
            <AgentLogo agentType={agentType} className="size-3.5" />
            {meta.label}
        </span>
    );
}
