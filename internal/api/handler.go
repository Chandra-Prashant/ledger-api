// Package api exposes the ledger over HTTP.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/Chandra-Prashant/ledger-api/internal/ledger"
)

type handler struct{ store *ledger.Store }

// New returns the router with all endpoints registered.
func New(store *ledger.Store) http.Handler {
	h := handler{store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /accounts", h.createAccount)
	mux.HandleFunc("POST /entries", h.postEntry)
	mux.HandleFunc("GET /accounts/{id}/statement", h.statement)
	mux.HandleFunc("GET /reports/trial-balance", h.trialBalance)
	return mux
}

func (h handler) createAccount(w http.ResponseWriter, r *http.Request) {
	var in ledger.Account
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	out, err := h.store.CreateAccount(r.Context(), in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (h handler) postEntry(w http.ResponseWriter, r *http.Request) {
	var in ledger.Entry
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	out, created, err := h.store.PostEntry(r.Context(), r.Header.Get("Idempotency-Key"), in)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, out)
}

func (h handler) statement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, fmt.Errorf("%w: bad account id", ledger.ErrInvalid))
		return
	}
	limit, err := queryInt(r, "limit", 50)
	if err != nil || limit < 1 || limit > 200 {
		writeError(w, fmt.Errorf("%w: limit must be 1 to 200", ledger.ErrInvalid))
		return
	}
	offset, err := queryInt(r, "offset", 0)
	if err != nil || offset < 0 {
		writeError(w, fmt.Errorf("%w: offset must be 0 or more", ledger.ErrInvalid))
		return
	}
	rows, err := h.store.Statement(r.Context(), id, limit, offset)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (h handler) trialBalance(w http.ResponseWriter, r *http.Request) {
	rows, err := h.store.TrialBalance(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func queryInt(r *http.Request, name string, def int) (int, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	return strconv.Atoi(v)
}

// decode reads exactly one JSON object of at most 1 MB.
func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: bad JSON: %v", ledger.ErrInvalid, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("%w: body must hold one JSON object", ledger.ErrInvalid)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

// writeError maps ledger errors to HTTP status codes.
func writeError(w http.ResponseWriter, err error) {
	status, msg := http.StatusInternalServerError, "internal error"
	switch {
	case errors.Is(err, ledger.ErrInvalid):
		status, msg = http.StatusBadRequest, err.Error()
	case errors.Is(err, ledger.ErrNotFound):
		status, msg = http.StatusNotFound, err.Error()
	case errors.Is(err, ledger.ErrConflict):
		status, msg = http.StatusConflict, err.Error()
	default:
		log.Printf("internal error: %v", err)
	}
	writeJSON(w, status, map[string]string{"error": msg})
}
