package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxAmount is the largest integer amount that fits PostgreSQL NUMERIC(14,2).
const MaxAmount = 999_999_999_999

// Bound category bytes so compound PostgreSQL B-tree keys fit comfortably.
const maxCategoryBytes = 256

type Validatable interface {
	Validate() error
}

func CheckValid(v Validatable) error {
	return v.Validate()
}

func (tx Transaction) Validate() error {
	if tx.Amount <= 0 {
		return fmt.Errorf("%w, got %d", ErrNonPositiveAmount, tx.Amount)
	}
	if int64(tx.Amount) > MaxAmount {
		return fmt.Errorf("%w of %d", ErrAmountTooLarge, MaxAmount)
	}
	if err := validateCategory(tx.Category); err != nil {
		return err
	}
	if tx.Date.IsZero() {
		return ErrZeroDate
	}
	if tx.Date.Year() < 1 || tx.Date.Year() > 9999 {
		return ErrInvalidDate
	}
	if invalidText(tx.Description) {
		return ErrInvalidText
	}
	return nil
}

func (b Budget) Validate() error {
	if err := validateCategory(b.Category); err != nil {
		return err
	}
	if b.Limit <= 0 {
		return fmt.Errorf("%w, got %d", ErrNonPositiveLimit, b.Limit)
	}
	if int64(b.Limit) > MaxAmount {
		return fmt.Errorf("%w of %d", ErrLimitTooLarge, MaxAmount)
	}
	return nil
}

func validateCategory(category string) error {
	if strings.TrimSpace(category) == "" {
		return ErrEmptyCategory
	}
	if len(category) > maxCategoryBytes {
		return fmt.Errorf("%w: maximum %d bytes", ErrCategoryTooLong, maxCategoryBytes)
	}
	if invalidText(category) {
		return ErrInvalidText
	}
	return nil
}

func invalidText(value string) bool {
	return !utf8.ValidString(value) || strings.ContainsRune(value, 0)
}

const (
	maxImportWorkers = 32
	maxImportItems   = 1_000
)

func ValidateImport(items int, workers int64) error {
	if workers < 1 || workers > maxImportWorkers {
		return fmt.Errorf("workers must be an integer between 1 and %d", maxImportWorkers)
	}
	if items > maxImportItems {
		return fmt.Errorf("import must contain at most %d transactions", maxImportItems)
	}
	return nil
}
