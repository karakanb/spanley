package services

import (
	"context"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/spanley"
	"app/telemetry"
)

type Services struct {
	VerifiedDomains       map[string]int64
	BootstrapToken        string
	Production            bool
	MailConfigured        bool
	MultiTenant           bool
	AppURL                string
	GoogleOAuthEnabled    bool
	TraceStore            *spanley.TraceStore
	Pricing               *spanley.Pricing
	Summaries             *spanley.Summaries
	S3Bucket              string
	S3Region              string
	S3Endpoint            string
	DeviceIngestPerMinute int
	OrgIngestPerMinute    int
}

func New(env *config.Env, app *laravel.App) Services {
	s3Bucket := env.String("AWS_BUCKET", "")
	s3Region := env.String("AWS_DEFAULT_REGION", "us-east-1")
	s3Endpoint := env.String("AWS_ENDPOINT", "")
	s3Disk := env.String("SPANLEY_S3_DISK", "s3")
	googleConfigured := env.String("GOOGLE_CLIENT_ID", "") != "" && env.String("GOOGLE_CLIENT_SECRET", "") != ""

	devRate := env.Int("SPANLEY_INGEST_RATE_PER_MIN", 180)
	if devRate <= 0 {
		devRate = 180
	}
	orgRate := env.Int("SPANLEY_ORG_INGEST_RATE_PER_MIN", 1800)
	if orgRate <= 0 {
		orgRate = 1800
	}

	domains := map[string]int64{}
	for _, pair := range strings.Split(env.String("SPANLEY_VERIFIED_DOMAINS", ""), ",") {
		domain, id, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if n, err := strconv.ParseInt(id, 10, 64); ok && err == nil && n > 0 {
			domains[strings.ToLower(domain)] = n
		}
	}
	environment := env.String("APP_ENV", "production")
	production := environment != "local" && environment != "testing"
	telemetry.Configure(env, production)
	mailer := env.String("MAIL_MAILER", "log")
	store := spanley.NewTraceStore(s3Disk, s3Bucket != "")
	store.AllowLocalFallback = !production
	return Services{
		Production:            production,
		MailConfigured:        mailer != "log" && (mailer != "resend" || env.String("RESEND_API_KEY", "") != ""),
		BootstrapToken:        env.String("SPANLEY_BOOTSTRAP_TOKEN", ""),
		VerifiedDomains:       domains,
		MultiTenant:           env.Bool("SPANLEY_MULTI_TENANT", false),
		AppURL:                env.String("APP_URL", "http://localhost:8000"),
		GoogleOAuthEnabled:    googleConfigured,
		TraceStore:            store,
		Pricing:               spanley.NewPricing(),
		Summaries:             &spanley.Summaries{OllamaURL: spanley.OllamaAPI(env.String("SPANLEY_OLLAMA_URL", ""))},
		S3Bucket:              s3Bucket,
		S3Region:              s3Region,
		S3Endpoint:            s3Endpoint,
		DeviceIngestPerMinute: devRate,
		OrgIngestPerMinute:    orgRate,
	}
}

// InviteLinksSuffice reports whether an invitation link alone lets a new person join. Without
// email there is no way to deliver a code, so admins hand the link over privately. Servers shared
// by separate organizations still need proof of mailbox ownership.
func (s Services) InviteLinksSuffice() bool {
	return !s.MailConfigured && !s.MultiTenant
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
