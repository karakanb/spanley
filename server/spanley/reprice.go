package spanley

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/numeric"
)

// RepriceResult summarizes a re-pricing run.
type RepriceResult struct {
	Models   []string // models whose prices changed
	Events   int      // events whose stored cost changed
	Sessions int64    // sessions whose totals were recounted
	Unpriced []string
}

type pricedEvent struct {
	ID               int64
	TraceSessionID   int64
	Model            string
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CostUSD          numeric.Decimal
}

const (
	repriceChunk        = 5000
	repriceSessionBatch = 50
)

// Reprice brings stored costs in line with next. Only events whose model is priced differently than in prev
// (every model, when prev is nil) are looked at, and only rows whose cost actually changes are written. Each
// chunk commits on its own, so a run that stops partway resumes where it left off when run again.
func Reprice(ctx context.Context, prev, next *Catalogue) (RepriceResult, error) {
	var res RepriceResult

	known, err := db.Select[string](ctx, `
		select distinct coalesce(nullif(r.model, ''), s.model_name, '') as model
		from trace_daily_rollups r
		join trace_sessions s on s.id = r.trace_session_id
		where r.token_events > 0
	`)
	if err != nil {
		return res, fmt.Errorf("list priced models: %w", err)
	}
	for _, m := range known {
		price, ok := next.Lookup(m)
		if !ok && m != "" {
			res.Unpriced = append(res.Unpriced, m)
		}
		if prev != nil {
			before, wasOK := prev.Lookup(m)
			if wasOK == ok && reflect.DeepEqual(before, price) {
				continue
			}
		}
		res.Models = append(res.Models, m)
	}
	sort.Strings(res.Unpriced)
	sort.Strings(res.Models)
	if len(res.Models) == 0 {
		return res, nil
	}

	// Sessions holding the changed models are recounted even when no event cost changes this run, because a
	// run that stopped after storing event costs left their totals behind.
	sessions, err := db.Select[int64](ctx, `
		select distinct r.trace_session_id
		from trace_daily_rollups r
		join trace_sessions s on s.id = r.trace_session_id
		where r.token_events > 0 and coalesce(nullif(r.model, ''), s.model_name, '') in (`+placeholders(len(res.Models))+`)
		order by 1
	`, stringArgs(res.Models)...)
	if err != nil {
		return res, fmt.Errorf("list sessions to re-price: %w", err)
	}

	// Ingestion keeps running meanwhile, and a request that started before the new prices loaded stores events
	// at the old ones, so a second pass picks up whatever arrived during the first.
	var after int64
	for pass := 0; pass < 2; pass++ {
		touched, last, n, err := repriceEvents(ctx, next, res.Models, after)
		if err != nil {
			return res, err
		}
		res.Events += n
		after = last
		if pass > 0 {
			sessions = touched
		}
		if err := recountCosts(ctx, sessions); err != nil {
			return res, err
		}
		res.Sessions += int64(len(sessions))
		if n == 0 && pass > 0 {
			break
		}
	}
	return res, nil
}

// repriceEvents stores next's cost on every event after the given id whose model is one of models, and returns
// the sessions it changed, the last id it looked at and how many events changed.
func repriceEvents(ctx context.Context, next *Catalogue, models []string, after int64) ([]int64, int64, int, error) {
	touched := map[int64]bool{}
	changed := 0
	for {
		args := append([]any{after}, stringArgs(models)...)
		args = append(args, repriceChunk)
		rows, err := db.Select[pricedEvent](ctx, `
			select e.id, e.trace_session_id, coalesce(nullif(e.model, ''), s.model_name, '') as model,
				e.input_tokens, e.output_tokens, e.cache_read_tokens, e.cache_write_tokens, e.cost_usd
			from trace_events e
			join trace_sessions s on s.id = e.trace_session_id
			where e.id > ?
				and (e.input_tokens + e.output_tokens + e.cache_read_tokens + e.cache_write_tokens) > 0
				and coalesce(nullif(e.model, ''), s.model_name, '') in (`+placeholders(len(models))+`)
			order by e.id
			limit ?
		`, args...)
		if err != nil {
			return nil, after, changed, fmt.Errorf("load events to price: %w", err)
		}
		if len(rows) == 0 {
			break
		}
		after = rows[len(rows)-1].ID

		values := make([]string, 0, len(rows))
		vargs := make([]any, 0, len(rows)*2)
		for _, ev := range rows {
			cost := usd(next.Cost(ev.Model, ev.InputTokens, ev.OutputTokens, ev.CacheReadTokens, ev.CacheWriteTokens))
			if cost.Equal(ev.CostUSD) {
				continue
			}
			values = append(values, "(cast(? as bigint), cast(? as numeric))")
			vargs = append(vargs, ev.ID, cost.String())
			touched[ev.TraceSessionID] = true
		}
		if len(values) == 0 {
			continue
		}
		updated, err := db.Exec(ctx, `
			update trace_events e set cost_usd = v.cost
			from (values `+strings.Join(values, ", ")+`) as v(id, cost)
			where e.id = v.id and e.cost_usd is distinct from v.cost
		`, vargs...)
		if err != nil {
			return nil, after, changed, fmt.Errorf("store event costs: %w", err)
		}
		n, _ := updated.RowsAffected()
		changed += int(n)
	}

	ids := make([]int64, 0, len(touched))
	for id := range touched {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, after, changed, nil
}

// recountCosts sums each session's cost and daily rollups from its events, holding the session rows that
// ingestion locks, so a batch landing at the same time is counted exactly once.
func recountCosts(ctx context.Context, sessions []int64) error {
	for batch := range slices.Chunk(sessions, repriceSessionBatch) {
		err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
			in := placeholders(len(batch))
			if _, err := db.Exec(ctx, "select id from trace_sessions where id in ("+in+") order by id for update", int64Args(batch)...); err != nil {
				return err
			}
			if _, err := db.Exec(ctx, `
				update trace_sessions s
				set estimated_cost_usd = coalesce((select sum(e.cost_usd) from trace_events e where e.trace_session_id = s.id), 0)
				where s.id in (`+in+`)
			`, int64Args(batch)...); err != nil {
				return err
			}
			return RebuildRollups(ctx, batch)
		})
		if err != nil {
			return fmt.Errorf("total session costs: %w", err)
		}
	}
	return nil
}

func stringArgs(values []string) []any {
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}
	return args
}
