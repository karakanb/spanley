package sessions

import (
	"errors"
	"net/http"
	"strconv"

	"go.laravel.com/ai"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/spanley"
)

// Summarize writes or rewrites one session's summary while the admin waits.
func Summarize(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}
	id, err := r.PathInt("session")
	if err != nil {
		return web.Fail(err)
	}
	session, err := model.Query[models.TraceSession]().WhereEq("id", id).WhereEq("organization_id", org.ID).First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	summaries := services.From(r).Summaries
	settings, err := summaries.Settings(r, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	err = summaries.Summarize(r, settings, &session)
	unusable, _ := errors.AsType[*ai.InvalidOutputError](err)
	switch {
	case err == nil:
		spanley.RecordAudit(r, org.ID, &user.ID, nil, "session.summarized", "trace_session", strconv.FormatInt(id, 10), nil, r.IP())
		inertia.Flash(r, "status", "Summary written.")
	case errors.Is(err, spanley.ErrSummariesOff):
		inertia.Flash(r, "error", "Session summaries are turned off. Turn them on in Settings first.")
	case errors.Is(err, spanley.ErrSummaryLimit):
		inertia.Flash(r, "error", "Today's summary limit is used up. Raise it in Settings, or try again tomorrow (UTC).")
	case errors.Is(err, spanley.ErrNothingToSummarize):
		inertia.Flash(r, "error", "This session has no conversation to summarize.")
	case unusable != nil:
		inertia.Flash(r, "error", "The model's answer wasn't usable as a summary. Try again, or choose another model in Settings.")
	default:
		inertia.Flash(r, "error", spanley.DescribeSummaryError(err))
	}
	return web.Back()
}
