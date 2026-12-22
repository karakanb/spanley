import * as React from 'react';
import { EmptyState } from '@/components/EmptyState';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { type HourCount, toLocalWeek } from '@/lib/analytics';

const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
const hourLabel = (h: number) => `${String(h).padStart(2, '0')}:00`;

/** Sessions by the weekday and hour they began, in the viewer's time zone. */
export function StartsCard({ starts }: { starts: HourCount[] }) {
    const grid = React.useMemo(() => toLocalWeek(starts, new Date().getTimezoneOffset()), [starts]);
    const max = Math.max(...grid.flat());

    return (
        <Card>
            <CardHeader>
                <CardTitle>When sessions start</CardTitle>
                <CardDescription>By weekday and hour, in your time zone</CardDescription>
            </CardHeader>
            <CardContent>
                {max === 0 ? (
                    <EmptyState className="h-64" title="No sessions started in this period" />
                ) : (
                    <div className="grid grid-cols-[2.25rem_repeat(24,minmax(0,1fr))] gap-[3px] text-[11px] text-muted-foreground">
                        {grid.map((hours, d) => (
                            <React.Fragment key={DAYS[d]}>
                                <span className="self-center">{DAYS[d]}</span>
                                {hours.map((n, h) => (
                                    <div
                                        key={h}
                                        role="img"
                                        aria-label={`${DAYS[d]} ${hourLabel(h)}: ${n} sessions`}
                                        title={`${DAYS[d]} ${hourLabel(h)} · ${n} ${n === 1 ? 'session' : 'sessions'}`}
                                        className="h-7 rounded-[3px] bg-muted/50"
                                        style={
                                            n > 0
                                                ? {
                                                      backgroundColor: `color-mix(in oklab, var(--chart-1) ${Math.round((n / max) * 80) + 15}%, var(--card))`,
                                                  }
                                                : undefined
                                        }
                                    />
                                ))}
                            </React.Fragment>
                        ))}
                        <span />
                        {Array.from({ length: 24 }, (_, h) => (
                            <span key={h} className="text-center tabular-nums">
                                {h % 6 === 0 ? h : ''}
                            </span>
                        ))}
                    </div>
                )}
            </CardContent>
        </Card>
    );
}
