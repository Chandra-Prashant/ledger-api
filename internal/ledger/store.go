package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lib/pq"
)

//go:embed schema.sql
var schema string

// Store reads and writes ledger data in PostgreSQL.
type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Migrate creates the tables if they do not exist.
func (s *Store) Migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, schema)
	return err
}

func pgCode(err error) string {
	var pe *pq.Error
	if errors.As(err, &pe) {
		return string(pe.Code)
	}
	return ""
}

func (s *Store) CreateAccount(ctx context.Context, a Account) (Account, error) {
	if err := a.Validate(); err != nil {
		return Account{}, err
	}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO accounts (name, type) VALUES ($1, $2) RETURNING id`,
		a.Name, a.Type).Scan(&a.ID)
	if pgCode(err) == "23505" { // unique_violation
		return Account{}, fmt.Errorf("%w: account name already exists", ErrConflict)
	}
	return a, err
}

// PostEntry saves an entry and its lines in one transaction. Repeating a
// request with the same key returns the original entry (created is false).
func (s *Store) PostEntry(ctx context.Context, key string, e Entry) (out Entry, created bool, err error) {
	if key == "" {
		return out, false, fmt.Errorf("%w: Idempotency-Key header is required", ErrInvalid)
	}
	if err := e.Validate(); err != nil {
		return out, false, err
	}
	body, err := json.Marshal(struct {
		D string
		L []Line
	}{e.Description, e.Lines})
	if err != nil {
		return out, false, err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(body))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback() // does nothing after a successful commit

	// If another request holds the same key, this waits for it to finish.
	err = tx.QueryRowContext(ctx,
		`INSERT INTO entries (idempotency_key, request_hash, description)
		 VALUES ($1, $2, $3)
		 ON CONFLICT (idempotency_key) DO NOTHING
		 RETURNING id, created_at`,
		key, hash, e.Description).Scan(&e.ID, &e.CreatedAt)

	if errors.Is(err, sql.ErrNoRows) {
		var oldHash string
		err = tx.QueryRowContext(ctx,
			`SELECT id, created_at, request_hash FROM entries WHERE idempotency_key = $1`,
			key).Scan(&e.ID, &e.CreatedAt, &oldHash)
		if err != nil {
			return out, false, err
		}
		if oldHash != hash {
			return out, false, fmt.Errorf("%w: key was already used for a different request", ErrConflict)
		}
		return e, false, nil
	}
	if err != nil {
		return out, false, err
	}

	for _, l := range e.Lines {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO lines (entry_id, account_id, amount) VALUES ($1, $2, $3)`,
			e.ID, l.AccountID, l.Amount)
		if pgCode(err) == "23503" { // foreign_key_violation
			return out, false, fmt.Errorf("%w: account %d does not exist", ErrInvalid, l.AccountID)
		}
		if err != nil {
			return out, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return out, false, err
	}
	return e, true, nil
}

// StatementRow is one movement on an account with the balance after it.
type StatementRow struct {
	EntryID     int64  `json:"entry_id"`
	Description string `json:"description"`
	Amount      int64  `json:"amount_paise"`
	Balance     int64  `json:"balance_paise"`
}

// Statement returns a page of an account's history, oldest first.
func (s *Store) Statement(ctx context.Context, accountID int64, limit, offset int) ([]StatementRow, error) {
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1)`,
		accountID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("%w: account %d", ErrNotFound, accountID)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id AS entry_id, e.description, l.amount,
		        (SUM(l.amount) OVER (ORDER BY e.id, l.id))::BIGINT AS balance
		 FROM lines l JOIN entries e ON e.id = l.entry_id
		 WHERE l.account_id = $1
		 ORDER BY e.id, l.id
		 LIMIT $2 OFFSET $3`, accountID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []StatementRow{}
	for rows.Next() {
		var r StatementRow
		if err := rows.Scan(&r.EntryID, &r.Description, &r.Amount, &r.Balance); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// BalanceRow is one account in the trial balance.
type BalanceRow struct {
	Account
	Balance int64 `json:"balance_paise"`
}

// TrialBalance returns every account's balance. The balances add up to zero.
func (s *Store) TrialBalance(ctx context.Context) ([]BalanceRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT a.id, a.name, a.type, COALESCE(SUM(l.amount), 0)::BIGINT
		 FROM accounts a LEFT JOIN lines l ON l.account_id = a.id
		 GROUP BY a.id
		 ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []BalanceRow{}
	for rows.Next() {
		var b BalanceRow
		if err := rows.Scan(&b.ID, &b.Name, &b.Type, &b.Balance); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
