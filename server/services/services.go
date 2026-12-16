package services

import (
	"context"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/tracey"
)

type Services struct {
	VerifiedDomains       map[string]int64
	BootstrapToken        string
	Production            bool
	MailConfigured        bool
	MultiTenant           bool
	AppURL                string
	GoogleOAuthEnabled    bool
	TraceStore            *tracey.TraceStore
	Pricing               *tracey.Pricing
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
	s3Disk := env.String("TRACEY_S3_DISK", "s3")
	googleConfigured := env.String("GOOGLE_CLIENT_ID", "") != "" && env.String("GOOGLE_CLIENT_SECRET", "") != ""

	devRate := env.Int("TRACEY_INGEST_RATE_PER_MIN", 600)
	if devRate <= 0 {
		devRate = 600
	}
	orgRate := env.Int("TRACEY_ORG_INGEST_RATE_PER_MIN", 6000)
	if orgRate <= 0 {
		orgRate = 6000
	}

	domains := map[string]int64{}
	for _, pair := range strings.Split(env.String("TRACEY_VERIFIED_DOMAINS", ""), ",") {
		domain, id, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if n, err := strconv.ParseInt(id, 10, 64); ok && err == nil && n > 0 {
			domains[strings.ToLower(domain)] = n
		}
	}
	environment := env.String("APP_ENV", "production")
	store := tracey.NewTraceStore(s3Disk, s3Bucket != "")
	store.AllowLocalFallback = environment == "local" || environment == "testing"
	return Services{
		Production:            environment != "local" && environment != "testing",
		MailConfigured:        env.String("MAIL_MAILER", "log") != "log",
		BootstrapToken:        env.String("TRACEY_BOOTSTRAP_TOKEN", ""),
		VerifiedDomains:       domains,
		MultiTenant:           env.Bool("TRACEY_MULTI_TENANT", false),
		AppURL:                env.String("APP_URL", "http://localhost:8000"),
		GoogleOAuthEnabled:    googleConfigured,
		TraceStore:            store,
		Pricing:               tracey.NewPricing(),
		S3Bucket:              s3Bucket,
		S3Region:              s3Region,
		S3Endpoint:            s3Endpoint,
		DeviceIngestPerMinute: devRate,
		OrgIngestPerMinute:    orgRate,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
