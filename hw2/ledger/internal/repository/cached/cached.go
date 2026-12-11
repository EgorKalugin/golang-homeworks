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

type ReportSource interface {
	domain.CategoryTotalsReader
	ReportVersion(context.Context) (string, error)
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
	var totals []domain.CategoryTotal
	cacheCtx, cancel := context.WithTimeout(ctx, cacheTimeout)
	found, err := r.kv.GetJSON(cacheCtx, key, &totals)
	cancel()
	if err != nil {
		log.Printf("report cache: %v", err)
	} else if found {
		log.Printf("report cache hit: %s", key)
		return totals, nil
	}
	log.Printf("report cache miss: %s", key)

	if version == initialVersion {
		// Every data write creates a version. This snapshot was empty when
		// we read it, even if a concurrent first write has since committed.
		totals = []domain.CategoryTotal{}
	} else {
		totals, err = r.source.TotalsByCategory(ctx, from, to)
		if err != nil {
			return nil, err
		}
	}
	cacheCtx, cancel = context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	if err := r.kv.SetJSON(cacheCtx, key, totals, reportTTL); err != nil {
		log.Printf("report cache: %v", err)
	}
	return totals, nil
}
