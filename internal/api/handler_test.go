package api

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chandra-Prashant/ledger-api/internal/ledger"
	_ "github.com/lib/pq"
)

// Twenty identical requests sent together must create only one entry.
func TestConcurrentRetriesCreateOneEntry(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := ledger.NewStore(db)
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	cash, err := store.CreateAccount(ctx, ledger.Account{Name: "Cash " + suffix, Type: "asset"})
	if err != nil {
		t.Fatal(err)
	}
	sales, err := store.CreateAccount(ctx, ledger.Account{Name: "Sales " + suffix, Type: "income"})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(New(store))
	defer srv.Close()
	body := `{"description":"sale","lines":[{"account_id":` + strconv.FormatInt(cash.ID, 10) +
		`,"amount_paise":500},{"account_id":` + strconv.FormatInt(sales.ID, 10) + `,"amount_paise":-500}]}`

	var wg sync.WaitGroup
	codes := make(chan int, 20)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest("POST", srv.URL+"/entries", strings.NewReader(body))
			req.Header.Set("Idempotency-Key", "key-"+suffix)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				codes <- 0
				return
			}
			res.Body.Close()
			codes <- res.StatusCode
		}()
	}
	wg.Wait()
	close(codes)

	count := map[int]int{}
	for c := range codes {
		count[c]++
	}
	if count[http.StatusCreated] != 1 || count[http.StatusOK] != 19 {
		t.Fatalf("status counts = %v, want one 201 and nineteen 200", count)
	}
	rows, err := store.Statement(ctx, cash.ID, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Balance != 500 {
		t.Fatalf("statement = %+v, want one row with balance 500", rows)
	}
}
