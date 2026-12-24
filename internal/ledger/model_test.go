package ledger

import (
	"math"
	"testing"
)

func TestEntryValidate(t *testing.T) {
	tests := []struct {
		name    string
		amounts []int64
		ok      bool
	}{
		{"balanced", []int64{500, -500}, true},
		{"three lines", []int64{1180, -1000, -180}, true},
		{"unbalanced", []int64{500, -400}, false},
		{"one line", []int64{500}, false},
		{"zero amount", []int64{0, 0}, false},
		{"overflow", []int64{math.MaxInt64, math.MaxInt64, 2}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := Entry{Description: "test"}
			for i, a := range tc.amounts {
				e.Lines = append(e.Lines, Line{AccountID: int64(i + 1), Amount: a})
			}
			if err := e.Validate(); (err == nil) != tc.ok {
				t.Fatalf("Validate() error = %v, want ok = %v", err, tc.ok)
			}
		})
	}
}
