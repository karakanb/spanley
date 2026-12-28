import { type ClassValue, clsx } from 'clsx';
import { twMerge } from 'tailwind-merge';
import antigravityLogo from '@/assets/agents/antigravity.svg';
import claudeCodeLogo from '@/assets/agents/claude-code.svg';
import claudeLogo from '@/assets/agents/claude.svg';
import codexLogo from '@/assets/agents/codex.svg';
import opencodeLogo from '@/assets/agents/opencode.svg';
import type { SessionOutcome } from '@/types';

export function cn(...inputs: ClassValue[]) {
    return twMerge(clsx(inputs));
}

export interface AgentMeta {
    id: string;
    label: string;
    shortLabel: string;
    /** CSS color for marks (dots, bars, lines). Never use it for text. */
    color: string;
    /** URL of the agent's brand mark, when it has one. */
    logo?: string;
}

// Each agent owns a fixed categorical chart slot, so its color never changes with rank or filters.
export const AGENT_META: Record<string, AgentMeta> = {
    claude_code: {
        id: 'claude_code',
        label: 'Claude Code',
        shortLabel: 'Claude Code',
        color: 'var(--chart-2)',
        logo: claudeCodeLogo,
    },
    antigravity: {
        id: 'antigravity',
        label: 'Antigravity',
        shortLabel: 'Antigravity',
        color: 'var(--chart-3)',
        logo: antigravityLogo,
    },
    codex: { id: 'codex', label: 'Codex', shortLabel: 'Codex', color: 'var(--chart-1)', logo: codexLogo },
    opencode: {
        id: 'opencode',
        label: 'OpenCode',
        shortLabel: 'OpenCode',
        color: 'var(--chart-5)',
        logo: opencodeLogo,
    },
    claude_cowork: {
        id: 'claude_cowork',
        label: 'Claude Cowork',
        shortLabel: 'Cowork',
        color: 'var(--chart-7)',
        logo: claudeLogo,
    },
};

export function getAgentMeta(agentType: string): AgentMeta {
    return (
        AGENT_META[agentType] ?? {
            id: agentType,
            label: agentType,
            shortLabel: agentType,
            color: 'var(--muted-foreground)',
        }
    );
}

/** Fixed-order categorical palette for non-agent series (models, tools, repos). */
export const SERIES_COLORS = [
    'var(--chart-1)',
    'var(--chart-2)',
    'var(--chart-3)',
    'var(--chart-4)',
    'var(--chart-5)',
    'var(--chart-6)',
    'var(--chart-7)',
    'var(--chart-8)',
] as const;

export function initials(name: string | null | undefined): string {
    const parts = (name ?? '').trim().split(/\s+/).filter(Boolean);
    if (parts.length === 0) return '?';
    return (parts[0][0] + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase();
}

export function formatNumber(n: number | null | undefined): string {
    const val = Number(n ?? 0);
    if (val >= 1_000_000_000) return `${(val / 1_000_000_000).toFixed(2)}B`;
    if (val >= 1_000_000) return `${(val / 1_000_000).toFixed(2)}M`;
    if (val >= 1_000) return `${(val / 1_000).toFixed(1)}K`;
    return val.toLocaleString();
}

const compactNumber = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 });
const compactCurrency = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    notation: 'compact',
    minimumFractionDigits: 0,
    maximumFractionDigits: 1,
});

/** Short labels for chart axes, where every character costs width: 900M, 1.8B, $5.9K. */
export function formatAxisNumber(n: number): string {
    return compactNumber.format(n);
}

export function formatAxisCost(n: number): string {
    return compactCurrency.format(n);
}

export function formatBytes(bytes: number | null | undefined): string {
    const b = Number(bytes ?? 0);
    if (b === 0) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.min(Math.floor(Math.log(b) / Math.log(1024)), units.length - 1);
    return `${(b / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export function formatCost(amount: number | string | null | undefined): string {
    const n = Number(amount ?? 0);
    if (!Number.isFinite(n)) return '$0.00';
    if (n < 0.01 && n > 0) return `$${n.toFixed(4)}`;
    return `$${n.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

export function formatRelativeTime(iso: string | null | undefined): string {
    if (!iso) return 'Never';
    const d = new Date(iso);
    const diffSec = Math.floor((Date.now() - d.getTime()) / 1000);
    if (diffSec < 60) return 'just now';
    if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
    if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
    if (diffSec < 86400 * 30) return `${Math.floor(diffSec / 86400)}d ago`;
    return d.toLocaleDateString();
}

export function isDeviceOnline(lastSeenAt: string | null | undefined): boolean {
    if (!lastSeenAt) return false;
    return Date.now() - new Date(lastSeenAt).getTime() < 15 * 60 * 1000;
}

/** Session titles are often the first prompt verbatim, including agent wrapper tags like <USER_REQUEST>. */
export function cleanSessionTitle(raw: string | null | undefined, max = 120): string {
    const text = (raw ?? '')
        .replace(/<\/?[A-Za-z_][\w-]*>/g, ' ')
        .replace(/\s+/g, ' ')
        .trim();
    return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}

/** The title to show for a session: the one from its summary, or else the agent's or the first prompt. */
export function sessionTitle(
    s: { summary_title: string | null; title: string | null; external_session_id: string },
    max?: number,
): string {
    return cleanSessionTitle(s.summary_title, max) || cleanSessionTitle(s.title, max) || s.external_session_id;
}

export const OUTCOME_LABEL: Record<SessionOutcome, string> = {
    completed: 'Completed',
    partial: 'Partly done',
    failed: 'Not achieved',
    unclear: 'Unclear',
};
