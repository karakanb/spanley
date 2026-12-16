import { ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { formatNumber } from '@/lib/utils';

export function DataTablePagination({
    page,
    perPage,
    total,
    totalPages,
    pageSizes = [25, 50, 100, 200],
    onPage,
    onPerPage,
}: {
    page: number;
    perPage: number;
    total: number;
    totalPages: number;
    pageSizes?: number[];
    onPage: (page: number) => void;
    onPerPage: (perPage: number) => void;
}) {
    const start = total === 0 ? 0 : (page - 1) * perPage + 1;
    const end = Math.min(page * perPage, total);
    return (
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-sm text-muted-foreground">
            <span className="tabular-nums">
                {formatNumber(start)}–{formatNumber(end)} of {formatNumber(total)}
            </span>
            <div className="flex items-center gap-4 lg:gap-6">
                <div className="flex items-center gap-2">
                    <span className="hidden sm:inline">Rows per page</span>
                    <Select value={String(perPage)} onValueChange={(v) => onPerPage(Number(v))}>
                        <SelectTrigger size="sm" className="h-8 w-[72px]">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent side="top">
                            {pageSizes.map((s) => (
                                <SelectItem key={s} value={String(s)}>
                                    {s}
                                </SelectItem>
                            ))}
                        </SelectContent>
                    </Select>
                </div>
                <span className="tabular-nums">
                    Page {page} of {totalPages}
                </span>
                <div className="flex items-center gap-1">
                    <Button
                        variant="outline"
                        size="icon-sm"
                        disabled={page <= 1}
                        onClick={() => onPage(1)}
                        aria-label="First page"
                    >
                        <ChevronsLeft />
                    </Button>
                    <Button
                        variant="outline"
                        size="icon-sm"
                        disabled={page <= 1}
                        onClick={() => onPage(page - 1)}
                        aria-label="Previous page"
                    >
                        <ChevronLeft />
                    </Button>
                    <Button
                        variant="outline"
                        size="icon-sm"
                        disabled={page >= totalPages}
                        onClick={() => onPage(page + 1)}
                        aria-label="Next page"
                    >
                        <ChevronRight />
                    </Button>
                    <Button
                        variant="outline"
                        size="icon-sm"
                        disabled={page >= totalPages}
                        onClick={() => onPage(totalPages)}
                        aria-label="Last page"
                    >
                        <ChevronsRight />
                    </Button>
                </div>
            </div>
        </div>
    );
}
