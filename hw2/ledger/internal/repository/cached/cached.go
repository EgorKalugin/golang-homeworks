package cached

import (
	"context"
	"fmt"
	"log"
	"time"

	"ledger/domain"
	"ledger/internal/cache"
)

const (
	ReportKeyPrefix = "report:summary:v2:"
	reportTTL       = 30 * time.Second
	cacheTimeout    = 200 * time.Millisecond
	dateLayout      = "2006-01-02"
	initialVersion  = "initial"
)

type versionSource interface {
	ReportVersion(context.Context) (string, error)
}

type ReportSource interface {
	domain.CategoryTotalsReader
	versionSource
}

type ReportRepository struct {
	source ReportSource
	kv     *cache.Cache
}

func NewReportRepository(source ReportSource, kv *cache.Cache) *ReportRepository {
	return &ReportRepository{source: source, kv: kv}
}

func (r *ReportRepository) TotalsByCategory(ctx context.Context, from, to time.Time) ([]domain.CategoryTotal, error) {
	// PostgreSQL changes the version in the same commit as the data. A delayed
	// Redis write can only populate a key for a prior version.
	version, err := r.source.ReportVersion(ctx)
	if err != nil {
		log.Printf("report cache version: %v", err)
		return r.source.TotalsByCategory(ctx, from, to)
	}
	if version == "" {
		version = initialVersion
	}

	key := fmt.Sprintf("%s%d:%s:%s:%s", ReportKeyPrefix, domain.UserID(ctx), version, from.Format(dateLayout), to.Format(dateLayout))
	return readThrough(ctx, r.kv, key, reportTTL, "report", func(ctx context.Context) ([]domain.CategoryTotal, error) {
		if version == initialVersion {
			// Every data write creates a version. This snapshot was empty when
			// we read it, even if a concurrent first write has since committed.
			return []domain.CategoryTotal{}, nil
		}
		return r.source.TotalsByCategory(ctx, from, to)
	})
}

func readThrough[T any](ctx context.Context, kv *cache.Cache, key string, ttl time.Duration, name string, load func(context.Context) (T, error)) (T, error) {
	var value T
	cacheCtx, cancel := context.WithTimeout(ctx, cacheTimeout)
	found, err := kv.GetJSON(cacheCtx, key, &value)
	cancel()
	if err != nil {
		log.Printf("%s cache: %v", name, err)
	} else if found {
		log.Printf("%s cache hit: %s", name, key)
		return value, nil
	}
	log.Printf("%s cache miss: %s", name, key)

	value, err = load(ctx)
	if err != nil {
		return value, err
	}
	cacheCtx, cancel = context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	if err := kv.SetJSON(cacheCtx, key, value, ttl); err != nil {
		log.Printf("%s cache: %v", name, err)
	}
	return value, nil
}
