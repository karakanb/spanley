package spanley

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/httpclient"
	"go.laravel.com/storage"
)

// ModelsDevURL is the open catalogue of model prices (https://models.dev) that Spanley prices tokens with.
const ModelsDevURL = "https://models.dev/api.json"

// PricingCachePath is where the latest fetched catalogue is kept on the default storage disk.
const PricingCachePath = "pricing/models-dev.json"

// pricedWithPath keeps the catalogue stored costs were computed with, so a refresh re-prices only the models
// whose prices changed since.
const pricedWithPath = "pricing/priced-with.json"

// pricingReloadEvery is how often a process looks for a catalogue another process (the queue worker running
// SyncModelPricing) cached, so ingestion prices with new rates within seconds of their arrival.
const pricingReloadEvery = 2 * time.Second

// The catalogue as of the last release, trimmed to prices, so costs work offline and before the first fetch.
//
//go:embed pricing/models-dev.json
var bundledCatalogue []byte

// Several providers resell the same model id; the model's own lab sets its list price, so it wins.
var preferredProviders = []string{
	"anthropic", "openai", "google", "deepseek", "zai", "moonshotai", "alibaba", "xai", "mistral", "minimax", "opencode",
}

// Rates are USD per million tokens.
type Rates struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
}

// ModelPrice is a model's rates, plus the higher rates some models charge once a prompt passes a size.
type ModelPrice struct {
	Rates
	Tiers []PriceTier
}

// PriceTier applies to requests whose prompt (input + cache reads + cache writes) is over Above tokens.
type PriceTier struct {
	Above int64
	Rates
}

// Cost is the USD cost of one model response.
func (p ModelPrice) Cost(input, output, cacheRead, cacheWrite int64) float64 {
	r := p.Rates
	prompt := input + cacheRead + cacheWrite
	for _, t := range p.Tiers {
		if prompt > t.Above {
			r = t.Rates
		}
	}
	return (float64(input)*r.Input + float64(output)*r.Output +
		float64(cacheRead)*r.CacheRead + float64(cacheWrite)*r.CacheWrite) / 1_000_000
}

// Catalogue maps model ids to prices.
type Catalogue struct {
	prices map[string]ModelPrice
	digest string
	raw    []byte
}

type modelsDevCost struct {
	Rates
	Tiers []struct {
		Rates
		Tier struct {
			Type string `json:"type"`
			Size int64  `json:"size"`
		} `json:"tier"`
	} `json:"tiers"`
	ContextOver200K *Rates `json:"context_over_200k"`
}

type modelsDevProvider struct {
	Models map[string]struct {
		Cost *json.RawMessage `json:"cost,omitempty"`
	} `json:"models"`
}

// TrimModelsDev keeps only the prices of a models.dev api.json document.
func TrimModelsDev(raw []byte) ([]byte, error) {
	var doc map[string]modelsDevProvider
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse models.dev catalogue: %w", err)
	}
	for pid, p := range doc {
		for mid, m := range p.Models {
			if m.Cost == nil {
				delete(p.Models, mid)
			}
		}
		if len(p.Models) == 0 {
			delete(doc, pid)
		}
	}
	if len(doc) == 0 {
		return nil, fmt.Errorf("models.dev catalogue has no prices")
	}
	return json.Marshal(doc)
}

// ParseCatalogue reads a (trimmed or full) models.dev api.json document.
func ParseCatalogue(raw []byte) (*Catalogue, error) {
	var doc map[string]struct {
		Models map[string]struct {
			Cost *modelsDevCost `json:"cost"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse models.dev catalogue: %w", err)
	}

	providers := make([]string, 0, len(doc))
	for pid := range doc {
		providers = append(providers, pid)
	}
	rank := func(pid string) int {
		for i, p := range preferredProviders {
			if p == pid {
				return i
			}
		}
		return len(preferredProviders)
	}
	sort.Slice(providers, func(i, j int) bool {
		ri, rj := rank(providers[i]), rank(providers[j])
		if ri != rj {
			return ri < rj
		}
		return providers[i] < providers[j]
	})

	c := &Catalogue{prices: map[string]ModelPrice{}}
	for _, pid := range providers {
		for mid, m := range doc[pid].Models {
			key := strings.ToLower(mid)
			if _, taken := c.prices[key]; taken || m.Cost == nil {
				continue
			}
			price := ModelPrice{Rates: m.Cost.Rates}
			for _, t := range m.Cost.Tiers {
				if t.Tier.Type == "context" && t.Tier.Size > 0 {
					price.Tiers = append(price.Tiers, PriceTier{Above: t.Tier.Size, Rates: t.Rates})
				}
			}
			if len(price.Tiers) == 0 && m.Cost.ContextOver200K != nil {
				price.Tiers = append(price.Tiers, PriceTier{Above: 200_000, Rates: *m.Cost.ContextOver200K})
			}
			sort.Slice(price.Tiers, func(i, j int) bool { return price.Tiers[i].Above < price.Tiers[j].Above })
			c.prices[key] = price
		}
	}
	return c, nil
}

var (
	effortSuffix = regexp.MustCompile(`-(minimal|low|medium|high|xhigh|max)$`)
	dateSuffix   = regexp.MustCompile(`-(\d{4}-\d{2}-\d{2}|\d{8})$`)
)

// Lookup finds a model's price. Agents report names a little differently from the catalogue: with a provider
// prefix ("deepseek/deepseek-v4.1-flash"), an effort suffix ("gemini-4-carbon-high") or a snapshot date.
func (c *Catalogue) Lookup(model string) (ModelPrice, bool) {
	name := strings.ToLower(strings.TrimSpace(model))
	if name == "" {
		return ModelPrice{}, false
	}
	if before, ok := strings.CutSuffix(name, ":free"); ok {
		if _, known := c.lookupName(before); known {
			return ModelPrice{}, true
		}
		name = before
	}
	return c.lookupName(name)
}

func (c *Catalogue) lookupName(name string) (ModelPrice, bool) {
	candidates := []string{name}
	if i := strings.LastIndex(name, "/"); i >= 0 {
		candidates = append(candidates, name[i+1:])
	}
	for _, n := range candidates {
		for _, v := range []string{n, effortSuffix.ReplaceAllString(n, ""), dateSuffix.ReplaceAllString(n, "")} {
			if p, ok := c.prices[v]; ok {
				return p, true
			}
		}
	}
	return ModelPrice{}, false
}

// Cost prices one response; models the catalogue doesn't know cost nothing.
func (c *Catalogue) Cost(model string, input, output, cacheRead, cacheWrite int64) float64 {
	p, ok := c.Lookup(model)
	if !ok {
		return 0
	}
	return p.Cost(input, output, cacheRead, cacheWrite)
}

// Pricing holds the catalogue in use, which a refresh swaps while requests read it.
type Pricing struct {
	mu        sync.RWMutex
	catalogue *Catalogue
	cachedAt  time.Time // modification time of the cached copy in use
	checkedAt time.Time
}

// NewPricing starts from the bundled catalogue.
func NewPricing() *Pricing {
	c, err := ParseCatalogue(bundledCatalogue)
	if err != nil {
		panic(err)
	}
	c.digest, c.raw = digest(bundledCatalogue), bundledCatalogue
	return &Pricing{catalogue: c}
}

// Catalogue returns the catalogue in use.
func (p *Pricing) Catalogue() *Catalogue {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.catalogue
}

// Current returns the catalogue in use, first picking up a newer cached copy that another process (the
// queue worker running SyncModelPricing) wrote. It looks at the cache at most every pricingReloadEvery.
func (p *Pricing) Current(ctx context.Context) *Catalogue {
	p.mu.Lock()
	due := time.Since(p.checkedAt) >= pricingReloadEvery
	if due {
		p.checkedAt = time.Now()
	}
	p.mu.Unlock()
	if due {
		_ = p.loadCached(ctx)
	}
	return p.Catalogue()
}

// loadCached uses the cached copy when it is newer than the catalogue in use, and returns its age.
func (p *Pricing) loadCached(ctx context.Context) time.Duration {
	meta, err := storage.Stat(ctx, PricingCachePath)
	if err != nil {
		return -1
	}
	p.mu.RLock()
	fresh := !meta.LastModified.After(p.cachedAt)
	p.mu.RUnlock()
	if !fresh {
		raw, err := storage.Get(ctx, PricingCachePath)
		if err != nil || p.use(raw, meta.LastModified) != nil {
			return -1
		}
	}
	return time.Since(meta.LastModified)
}

// use swaps in a catalogue.
func (p *Pricing) use(raw []byte, cachedAt time.Time) error {
	c, err := ParseCatalogue(raw)
	if err != nil {
		return err
	}
	c.digest, c.raw = digest(raw), raw
	p.mu.Lock()
	defer p.mu.Unlock()
	p.catalogue = c
	p.cachedAt = cachedAt
	return nil
}

func digest(b []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Refresh brings the catalogue up to date: it loads the cached copy, and fetches models.dev when that copy is
// older than maxAge (always, for maxAge 0).
func (p *Pricing) Refresh(ctx context.Context, maxAge time.Duration) error {
	if age := p.loadCached(ctx); maxAge > 0 && age >= 0 && age <= maxAge {
		return nil
	}

	res, err := httpclient.Timeout(60*time.Second).EnsureSuccessful().Get(ctx, ModelsDevURL)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", ModelsDevURL, err)
	}
	trimmed, err := TrimModelsDev(res.Body)
	if err != nil {
		return err
	}
	if err := storage.Put(ctx, PricingCachePath, trimmed); err != nil {
		return fmt.Errorf("cache pricing catalogue: %w", err)
	}
	cachedAt := time.Now()
	if meta, err := storage.Stat(ctx, PricingCachePath); err == nil {
		cachedAt = meta.LastModified
	}
	return p.use(trimmed, cachedAt)
}

// pricingLockFor outlasts the longest re-pricing run, so a crashed run's lock expires before the next one.
const pricingLockFor = 2 * time.Hour

// ErrPricingBusy reports that another process is already syncing prices.
var ErrPricingBusy = errors.New("another pricing sync is running")

// SyncPricing refreshes the catalogue and re-prices stored events whose model's prices changed since they were
// last priced (every model, with force). A failed fetch still re-prices with the catalogue at hand, then reports
// the failure. Only one sync runs at a time across processes; a second returns ErrPricingBusy.
func SyncPricing(ctx context.Context, p *Pricing, maxAge time.Duration, force bool) (*RepriceResult, error) {
	var (
		res        *RepriceResult
		refreshErr error
	)
	acquired, err := cache.Lock("spanley:pricing-sync", pricingLockFor).Run(ctx, func(ctx context.Context) error {
		refreshErr = p.Refresh(ctx, maxAge)
		next := p.Catalogue()

		var prev *Catalogue
		if raw, err := storage.Get(ctx, pricedWithPath); err == nil {
			if digest(raw) == next.digest && !force {
				return nil
			}
			if c, err := ParseCatalogue(raw); err == nil && !force {
				prev = c
			}
		}
		r, err := Reprice(ctx, prev, next)
		if err != nil {
			return err
		}
		res = &r
		return storage.Put(ctx, pricedWithPath, next.raw)
	})
	if err != nil {
		return res, err
	}
	if !acquired {
		return nil, ErrPricingBusy
	}
	return res, refreshErr
}
