import { useForm } from '@inertiajs/react';
import { CircleX } from 'lucide-react';
import * as React from 'react';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
    Card,
    CardAction,
    CardContent,
    CardDescription,
    CardFooter,
    CardHeader,
    CardTitle,
} from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect } from '@/components/ui/native-select';
import { Switch } from '@/components/ui/switch';
import { FieldError } from '@/layouts/AuthLayout';
import { formatRelativeTime } from '@/lib/utils';
import type { SummarySettings } from '@/types';

const PROVIDERS: Record<string, { name: string; model: string }> = {
    anthropic: { name: 'Anthropic', model: 'claude-haiku-5-5' },
    openai: { name: 'OpenAI', model: 'gpt-6-luna' },
    gemini: { name: 'Gemini', model: 'gemini-3.5-flash-lite' },
    ollama: { name: 'Ollama', model: 'llama3.2' },
};

export function SummarySettingsCard({ summaries, canManage }: { summaries: SummarySettings; canManage: boolean }) {
    const saved = summaries.settings;
    const form = useForm({
        enabled: saved.enabled,
        provider: saved.provider,
        model: saved.model ?? '',
        api_key: '',
        daily_limit: saved.daily_limit,
        backfill_days: saved.backfill_days,
    });
    const provider = PROVIDERS[form.data.provider];
    const local = form.data.provider === 'ollama';
    const keySaved = summaries.has_key && form.data.provider === saved.provider;

    const save = (e: React.FormEvent) => {
        e.preventDefault();
        form.put('/settings/summaries', { preserveScroll: true, onSuccess: () => form.setData('api_key', '') });
    };

    return (
        <form onSubmit={save} className="max-w-3xl">
            <Card>
                <CardHeader>
                    <CardTitle>Session summaries</CardTitle>
                    <CardDescription>
                        An AI model writes a title, what the agent did and how it ended, once a session has been quiet
                        for 30 minutes.
                    </CardDescription>
                    <CardAction>
                        <Badge variant={saved.enabled ? 'success' : 'muted'}>{saved.enabled ? 'On' : 'Off'}</Badge>
                    </CardAction>
                </CardHeader>
                <CardContent className="grid gap-6">
                    {saved.last_error && (
                        <Alert variant="destructive">
                            <CircleX />
                            <AlertDescription>
                                {saved.last_error} Summaries are paused and retry every 15 minutes
                                {saved.last_error_at && ` (last try ${formatRelativeTime(saved.last_error_at)})`}.
                            </AlertDescription>
                        </Alert>
                    )}
                    <div className="flex items-center justify-between gap-4">
                        <div className="grid gap-1">
                            <Label htmlFor="summaries-enabled">Summarize sessions</Label>
                            <p className="text-sm text-muted-foreground">
                                {local
                                    ? 'Prompts and replies go to the Ollama server your operator configured.'
                                    : `Excerpts of prompts and replies are sent to ${provider?.name}, billed to your API key. Tool output is not sent.`}
                            </p>
                        </div>
                        <Switch
                            id="summaries-enabled"
                            checked={form.data.enabled}
                            onCheckedChange={(v) => form.setData('enabled', v)}
                            disabled={!canManage}
                        />
                    </div>
                    <div className="grid gap-6 sm:grid-cols-2">
                        <div className="grid content-start gap-2">
                            <Label htmlFor="summaries-provider">Provider</Label>
                            <NativeSelect
                                id="summaries-provider"
                                value={form.data.provider}
                                onChange={(e) => form.setData((d) => ({ ...d, provider: e.target.value, model: '' }))}
                                disabled={!canManage}
                            >
                                {summaries.providers.map((id) => (
                                    <option key={id} value={id}>
                                        {PROVIDERS[id]?.name ?? id}
                                    </option>
                                ))}
                            </NativeSelect>
                            <FieldError message={form.errors.provider} />
                        </div>
                        <div className="grid content-start gap-2">
                            <Label htmlFor="summaries-model">Model</Label>
                            <Input
                                id="summaries-model"
                                className="font-mono"
                                placeholder={provider?.model}
                                value={form.data.model}
                                onChange={(e) => form.setData('model', e.target.value)}
                                disabled={!canManage}
                            />
                            <p className="text-sm text-muted-foreground">
                                Leave empty for the provider&apos;s low-cost model.
                            </p>
                            <FieldError message={form.errors.model} />
                        </div>
                        {!local && canManage && (
                            <div className="grid content-start gap-2 sm:col-span-2">
                                <Label htmlFor="summaries-key">API key</Label>
                                <Input
                                    id="summaries-key"
                                    type="password"
                                    autoComplete="off"
                                    placeholder={keySaved ? 'Saved. Enter a new key to replace it.' : ''}
                                    value={form.data.api_key}
                                    onChange={(e) => form.setData('api_key', e.target.value)}
                                    aria-invalid={!!form.errors.api_key}
                                />
                                <p className="text-sm text-muted-foreground">Stored encrypted and never shown again.</p>
                                <FieldError message={form.errors.api_key} />
                            </div>
                        )}
                        <div className="grid content-start gap-2">
                            <Label htmlFor="summaries-backfill">Start with</Label>
                            <NativeSelect
                                id="summaries-backfill"
                                value={form.data.backfill_days}
                                onChange={(e) => form.setData('backfill_days', Number(e.target.value))}
                                disabled={!canManage}
                            >
                                <option value={0}>New sessions only</option>
                                <option value={7}>Also the 7 days before</option>
                                <option value={30}>Also the 30 days before</option>
                            </NativeSelect>
                        </div>
                        <div className="grid content-start gap-2">
                            <Label htmlFor="summaries-limit">Daily limit</Label>
                            <Input
                                id="summaries-limit"
                                type="number"
                                min={1}
                                max={10000}
                                className="tabular-nums"
                                value={form.data.daily_limit}
                                onChange={(e) => form.setData('daily_limit', Number(e.target.value))}
                                disabled={!canManage}
                            />
                            <p className="text-sm text-muted-foreground">
                                Caps your spend. {summaries.used_today} of {saved.daily_limit} used today (UTC).
                            </p>
                            <FieldError message={form.errors.daily_limit} />
                        </div>
                    </div>
                </CardContent>
                {canManage && (
                    <CardFooter className="justify-end border-t">
                        <Button type="submit" size="sm" disabled={form.processing}>
                            {form.processing && form.data.enabled ? 'Checking the provider…' : 'Save'}
                        </Button>
                    </CardFooter>
                )}
            </Card>
        </form>
    );
}
