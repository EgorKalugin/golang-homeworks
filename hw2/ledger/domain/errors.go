package domain

import "errors"

var (
	ErrNonPositiveAmount = errors.New("amount must be positive")
	ErrEmptyCategory     = errors.New("category must not be empty")
	ErrCategoryTooLong   = errors.New("category is too long")
	ErrZeroDate          = errors.New("date must be set")
	ErrInvalidDate       = errors.New("date year is out of range")
	ErrNonPositiveLimit  = errors.New("limit must be positive")
	ErrAmountTooLarge    = errors.New("amount exceeds maximum")
	ErrLimitTooLarge     = errors.New("limit exceeds maximum")
	ErrInvalidText       = errors.New("text must contain valid UTF-8 without NUL characters")

	ErrBudgetExceeded = errors.New("budget exceeded")
	ErrBudgetNotFound = errors.New("budget not found")
	ErrInvalidPeriod  = errors.New("from must not be after to")
)

func IsValidationError(err error) bool {
	for _, target := range []error{
		ErrNonPositiveAmount, ErrEmptyCategory, ErrZeroDate, ErrNonPositiveLimit, ErrInvalidPeriod,
		ErrAmountTooLarge, ErrLimitTooLarge, ErrInvalidText, ErrCategoryTooLong, ErrInvalidDate,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
