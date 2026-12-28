package settings

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/spanley"
)

// summaryProps describes the settings without the key. Members see whether summaries are on and who gets the
// text; the rest is for admins.
func summaryProps(ctx context.Context, org *models.Organization, canManage bool) (map[string]any, error) {
	summaries := services.From(ctx).Summaries
	settings, err := summaries.Settings(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	used := 0
	if settings.UsedOn != nil && settings.UsedOn.Format(time.DateOnly) == time.Now().UTC().Format(time.DateOnly) {
		used = settings.UsedToday
	}
	if !canManage {
		settings.LastError, settings.LastErrorAt = nil, nil
	}
	return map[string]any{"settings": settings, "has_key": settings.APIKey != nil, "used_today": used, "providers": summaries.Providers()}, nil
}

type UpdateSummariesForm struct {
	Enabled      bool   `json:"enabled"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	APIKey       string `json:"api_key"`
	DailyLimit   int    `json:"daily_limit"`
	BackfillDays int    `json:"backfill_days"`
}

func (f *UpdateSummariesForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Provider, rule.Required),
		rule.Field(&f.Model, rule.Max(120)),
		rule.Field(&f.DailyLimit, rule.Min(1), rule.Max(10000)),
		rule.Field(&f.BackfillDays, rule.In(0, 7, 30)),
	)
}

func UpdateSummaries(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[UpdateSummariesForm]()
	if err != nil {
		return web.Fail(err)
	}
	summaries := services.From(r).Summaries
	if !slices.Contains(summaries.Providers(), form.Provider) {
		return web.Invalid("provider", "This server can't use that provider.")
	}
	settings, err := summaries.Settings(r, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	wasEnabled := settings.Enabled
	// A key only goes to the provider it was entered for.
	if form.Provider != settings.Provider || form.Provider == models.SummaryOllama {
		settings.APIKey = nil
	}
	if key := strings.TrimSpace(form.APIKey); key != "" && form.Provider != models.SummaryOllama {
		settings.APIKey = new(crypt.NewEncrypted(key))
	}
	settings.Enabled, settings.Provider, settings.Model = form.Enabled, form.Provider, strPtr(form.Model)
	settings.DailyLimit, settings.BackfillDays = form.DailyLimit, form.BackfillDays
	if form.Enabled {
		if settings.APIKey == nil && form.Provider != models.SummaryOllama {
			return web.Invalid("api_key", "Enter an API key for this provider.")
		}
		if err := summaries.Check(r, settings); err != nil {
			return web.Invalid("provider", spanley.DescribeSummaryError(err)+" Nothing was saved.")
		}
		if !wasEnabled {
			settings.EnabledAt = new(time.Now().UTC())
		}
	}
	if err := summaries.SaveSettings(r, settings); err != nil {
		return web.Fail(err)
	}
	spanley.RecordAudit(r, org.ID, &user.ID, nil, "summaries.updated", "organization", strconv.FormatInt(org.ID, 10), map[string]any{
		"enabled": form.Enabled, "provider": form.Provider, "model": form.Model, "daily_limit": form.DailyLimit, "backfill_days": form.BackfillDays,
	}, r.IP())
	inertia.Flash(r, "status", "Session summary settings saved.")
	return web.Back()
}
