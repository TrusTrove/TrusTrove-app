package db

import (
	"errors"
	"math/big"
	"os"
	"strings"
	"testing"
)

func TestValidateInvoiceAmounts(t *testing.T) {
	max := MaxInvoiceAmount.String()
	over := new(big.Int).Add(MaxInvoiceAmount, big.NewInt(1)).String()

	tests := []struct {
		name    string
		face    string
		funded  string
		wantErr bool
	}{
		{"typical", "1000000", "0", false},
		{"fully funded", "1000000", "1000000", false},
		{"zero", "0", "0", false},
		{"i128 max", max, max, false},
		{"negative face", "-1", "0", true},
		{"negative funded", "10", "-1", true},
		{"face above i128 max", over, "0", true},
		{"funded above i128 max", max, over, true},
		{"funded above face", "10", "11", true},
		{"fractional face", "10.5", "0", true},
		{"fractional funded", "10", "0.5", true},
		{"empty face", "", "0", true},
		{"empty funded", "10", "", true},
		{"not a number", "abc", "0", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateInvoiceAmounts(tt.face, tt.funded)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateInvoiceAmounts(%q, %q) error = %v, wantErr %v", tt.face, tt.funded, err, tt.wantErr)
			}
			if err != nil && !errors.Is(err, ErrInvalidInvoiceAmount) {
				t.Errorf("error %v does not wrap ErrInvalidInvoiceAmount", err)
			}
		})
	}
}

func TestMaxInvoiceAmountIsInt128Max(t *testing.T) {
	const want = "170141183460469231731687303715884105727"
	if got := MaxInvoiceAmount.String(); got != want {
		t.Fatalf("MaxInvoiceAmount = %s, want %s", got, want)
	}
}

// TestInsertInvoiceRejectsInvalidAmounts checks the validation runs before any
// SQL is sent: a nil Querier would panic if the insert were attempted.
func TestInsertInvoiceRejectsInvalidAmounts(t *testing.T) {
	inv := &DbInvoice{ID: "inv-1", FaceValue: "-5", FundedAmount: "0"}
	_, err := InsertInvoice(t.Context(), nil, inv)
	if !errors.Is(err, ErrInvalidInvoiceAmount) {
		t.Fatalf("InsertInvoice error = %v, want ErrInvalidInvoiceAmount", err)
	}
}

func TestUpdateInvoiceFundedRejectsInvalidAmount(t *testing.T) {
	err := UpdateInvoiceFunded(t.Context(), nil, "inv-1", "Funded", "-1", 1)
	if !errors.Is(err, ErrInvalidInvoiceAmount) {
		t.Fatalf("UpdateInvoiceFunded error = %v, want ErrInvalidInvoiceAmount", err)
	}
}

// TestAmountBoundsMigrationReportsBeforeActivating checks the structure of
// migration 024: bad historical rows are reported, then constraints are added.
func TestAmountBoundsMigrationReportsBeforeActivating(t *testing.T) {
	raw, err := os.ReadFile("migrations/024_add_invoice_amount_bounds.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := string(raw)
	report := strings.Index(sql, "RAISE EXCEPTION")
	activate := strings.Index(sql, "ADD CONSTRAINT")
	if report < 0 || activate < 0 {
		t.Fatalf("migration must both report violations and add constraints (report=%d, activate=%d)", report, activate)
	}
	if report > activate {
		t.Error("violation report must come before the constraints are added")
	}
	if !strings.Contains(sql, "170141183460469231731687303715884105727") {
		t.Error("migration must bound amounts by the i128 maximum")
	}
}
