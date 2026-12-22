package analytics

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/spanley"
)

// Index renders the analytics page. Each report is lazy, so changing one chart recomputes only that chart, and
// the lower half of the page loads in parallel once the top is on screen.
func Index(r *web.Request) *web.Response {
	q, s, _, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	period := map[string]string{"from": s.from.Format(time.DateOnly), "to": s.to.Format(time.DateOnly), "previous_from": "", "previous_to": ""}
	if s.compares() {
		period["previous_from"] = s.previousFrom.Format(time.DateOnly)
		period["previous_to"] = s.from.AddDate(0, 0, -1).Format(time.DateOnly)
	}

	return inertia.Render("Analytics/Index", inertia.Props{
		"query":   inertia.Always(q),
		"period":  inertia.Always(period),
		"options": inertia.Lazy(s.options),
		"summary": inertia.Lazy(s.summary),
		"trend": inertia.Lazy(func(ctx context.Context) (Trend, error) {
			return s.trend(ctx, q.Metric, q.Group)
		}),
		"tokenMix": inertia.Defer(s.tokenMix, "charts"),
		"breakdown": inertia.Lazy(func(ctx context.Context) (Breakdown, error) {
			return s.breakdown(ctx, q.By, q.Sort, q.Dir, breakdownRows)
		}),
		"matrix": inertia.Defer(func(ctx context.Context) (Matrix, error) {
			return s.matrix(ctx, q.Metric, q.Rows, q.Cols)
		}, "matrix"),
		"starts":      inertia.Defer(s.starts, "charts"),
		"topSessions": inertia.Defer(s.costliest, "sessions"),
		"storage":     inertia.Defer(s.storage, "sessions"),
	})
}

// Export downloads every group of the current breakdown as CSV.
func Export(r *web.Request) *web.Response {
	q, s, user, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	report, err := s.breakdown(r, q.By, q.Sort, q.Dir, 0)
	if err != nil {
		return web.Fail(err)
	}
	from, to := s.from.Format(time.DateOnly), s.to.Format(time.DateOnly)
	spanley.RecordAudit(r, s.org.ID, &user.ID, nil, "analytics.exported", "organization", strconv.FormatInt(s.org.ID, 10),
		map[string]any{"by": q.By, "from": from, "to": to, "rows": len(report.Rows)}, r.IP())

	return web.StreamDownload(fmt.Sprintf("spanley-%s-%s-to-%s.csv", q.By, from, to), func(w io.Writer) error {
		cw := csv.NewWriter(w)
		header := []string{q.By, "detail", "sessions", "members", "events", "tool_calls", "input_tokens", "output_tokens",
			"cache_read_tokens", "cache_write_tokens", "cache_hit_rate", "cost_usd", "cost_per_session_usd", "previous_cost_usd"}
		if err := cw.Write(header); err != nil {
			return err
		}
		for _, row := range report.Rows {
			previous := ""
			if s.compares() {
				previous = usd(row.PreviousCostUSD)
			}
			if err := spanley.WriteCSV(cw, []string{
				row.Label.Label, row.Detail, count(row.Sessions), count(row.Members), count(row.Events), count(row.ToolCalls),
				count(row.InputTokens), count(row.OutputTokens), count(row.CacheReadTokens), count(row.CacheWriteTokens),
				strconv.FormatFloat(row.CacheRate, 'f', 4, 64), usd(row.CostUSD), usd(row.SessionCost), previous,
			}); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()
	})
}

func read(r *web.Request) (Query, scope, *models.User, error) {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return Query{}, scope{}, nil, err
	}
	q, err := r.Query[Query]()
	if err != nil {
		return Query{}, scope{}, nil, err
	}
	s := q.normalize(org, time.Now())
	return q, s, user, nil
}

func count(n int64) string { return strconv.FormatInt(n, 10) }

func usd(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }
