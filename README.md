# Ledger API

A double-entry bookkeeping REST API in Go and PostgreSQL.

## Run

Needs Go 1.24+ and Docker.

```bash
docker compose up -d
# wait a few seconds for the database to start
export DATABASE_URL='postgres://ledger:ledger@127.0.0.1:5432/ledger?sslmode=disable'
go run ./cmd/server
```

## Try it

```bash
curl -d '{"name":"Cash","type":"asset"}'   localhost:8080/accounts
curl -d '{"name":"Sales","type":"income"}' localhost:8080/accounts
curl -H 'Idempotency-Key: inv-1' \
  -d '{"description":"Invoice 1","lines":[{"account_id":1,"amount_paise":50000},{"account_id":2,"amount_paise":-50000}]}' \
  localhost:8080/entries
curl localhost:8080/accounts/1/statement
curl localhost:8080/reports/trial-balance
```

## Test

```bash
TEST_DATABASE_URL="$DATABASE_URL" go test -race ./...
```

The database test adds sample rows, so use a development database.

## Endpoints

| Method | Path | Purpose |
|---|---|---|
| GET | /healthz | Health check |
| POST | /accounts | Create an account |
| POST | /entries | Post a balanced entry (needs Idempotency-Key) |
| GET | /accounts/{id}/statement?limit=&offset= | History with running balance |
| GET | /reports/trial-balance | All balances |

## Design decisions (know these before an interview)

- **Paise as int64:** floating-point numbers cannot store money exactly.
- **Signed amounts:** positive is debit, negative is credit, so a valid entry sums to zero.
- **Transaction:** the entry and all its lines are saved together or not at all.
- **Idempotency key:** a unique column plus `ON CONFLICT DO NOTHING` stops a retried request posting twice. A request hash rejects reuse of a key with different data.
- **Balances are calculated, not stored:** nothing can drift out of sync, but reads get slower as data grows.
- **Window function:** the running balance is computed before `LIMIT`, so later pages stay correct.
- **Errors:** sentinel errors wrapped with `%w`, mapped to HTTP codes with `errors.Is`.
- **Graceful shutdown:** a goroutine waits for the signal, then lets current requests finish.

## Limitations

No authentication, no editing or reversing entries, and the schema is created at startup instead of through versioned migrations. The balance rule is enforced by the application, not the database.
