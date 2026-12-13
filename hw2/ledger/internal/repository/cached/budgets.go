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
	BudgetKeyPrefix = "budgets:all:"
	budgetTTL       = 20 * time.Second
)

type BudgetRepository struct {
	domain.BudgetRepository
	versions versionSource
	kv       *cache.Cache
}

func NewBudgetRepository(source domain.BudgetRepository, versions versionSource, kv *cache.Cache) *BudgetRepository {
	return &BudgetRepository{BudgetRepository: source, versions: versions, kv: kv}
}

func (r *BudgetRepository) List(ctx context.Context) ([]domain.Budget, error) {
	// Budget writes advance this version in the same PostgreSQL transaction.
	version, err := r.versions.ReportVersion(ctx)
	if err != nil {
		log.Printf("budget list cache version: %v", err)
		return r.BudgetRepository.List(ctx)
	}
	if version == "" {
		version = initialVersion
	}

	key := fmt.Sprintf("%s%d:%s", BudgetKeyPrefix, domain.UserID(ctx), version)
	return readThrough(ctx, r.kv, key, budgetTTL, "budget list", r.BudgetRepository.List)
}
