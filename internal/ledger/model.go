// Package ledger holds the bookkeeping rules and the database access.
package ledger

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var (
	ErrInvalid  = errors.New("invalid input")
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// Account is a ledger account such as Cash or Sales.
type Account struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// Line is one side of an entry. A positive amount is a debit and a negative
// amount is a credit. Money is stored in paise to avoid floating-point errors.
type Line struct {
	AccountID int64 `json:"account_id"`
	Amount    int64 `json:"amount_paise"`
}

// Entry is a balanced set of lines recorded together.
type Entry struct {
	ID          int64     `json:"id"`
	Description string    `json:"description"`
	Lines       []Line    `json:"lines"`
	CreatedAt   time.Time `json:"created_at"`
}

var accountTypes = map[string]bool{
	"asset": true, "liability": true, "equity": true, "income": true, "expense": true,
}

func (a Account) Validate() error {
	if strings.TrimSpace(a.Name) == "" {
		return fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if !accountTypes[a.Type] {
		return fmt.Errorf("%w: type must be asset, liability, equity, income or expense", ErrInvalid)
	}
	return nil
}

// Validate enforces the double-entry rule: total debits equal total credits.
func (e Entry) Validate() error {
	if strings.TrimSpace(e.Description) == "" {
		return fmt.Errorf("%w: description is required", ErrInvalid)
	}
	if len(e.Lines) < 2 {
		return fmt.Errorf("%w: at least two lines are required", ErrInvalid)
	}
	var sum int64
	for _, l := range e.Lines {
		if l.Amount == 0 || l.Amount == math.MinInt64 {
			return fmt.Errorf("%w: invalid amount", ErrInvalid)
		}
		if (l.Amount > 0 && sum > math.MaxInt64-l.Amount) || (l.Amount < 0 && sum < math.MinInt64-l.Amount) {
			return fmt.Errorf("%w: amount too large", ErrInvalid)
		}
		sum += l.Amount
	}
	if sum != 0 {
		return fmt.Errorf("%w: debits and credits differ by %d paise", ErrInvalid, sum)
	}
	return nil
}
