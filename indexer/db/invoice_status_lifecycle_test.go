package db

import (
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var statusListRE = regexp.MustCompile(`status IN \(([^)]*)\)`)

// statusesInSQL returns the sorted status literals of the first
// "status IN (...)" check constraint in a migration file.
func statusesInSQL(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	m := statusListRE.FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatalf("%s: no status IN (...) list found", path)
	}
	var out []string
	for _, part := range strings.Split(m[1], ",") {
		out = append(out, strings.Trim(strings.TrimSpace(part), "'"))
	}
	sort.Strings(out)
	return out
}

func TestInvoiceStatusConstraintMatchesDocumentedLifecycle(t *testing.T) {
	raw, err := os.ReadFile("../../docs/openapi/indexer.yaml")
	if err != nil {
		t.Fatalf("read openapi spec: %v", err)
	}
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum []string `yaml:"enum"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse openapi spec: %v", err)
	}
	documented := append([]string(nil), spec.Components.Schemas["Invoice"].Properties["status"].Enum...)
	if len(documented) == 0 {
		t.Fatal("Invoice.status enum not found in OpenAPI spec")
	}
	sort.Strings(documented)

	for _, file := range []string{
		"migrations/012_add_integrity_constraints.sql",
		"migrations/031_report_invalid_invoice_status.sql",
	} {
		got := statusesInSQL(t, file)
		if strings.Join(got, ",") != strings.Join(documented, ",") {
			t.Errorf("%s allows %v, OpenAPI documents %v", file, got, documented)
		}
	}
}

func TestInvoiceStatusConstraintRejectsMalformedStatus(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()

	insert := func(id, status string) error {
		_, err := Pool.Exec(ctx, `
			INSERT INTO invoices (id, issuer, buyer, face_value, discount_bps, funded_amount, due_date, status, created_at)
			VALUES ($1, 'GISSUERSTATUSCHECK', 'GBUYERSTATUSCHECK', 100, 0, 0, 1700000000, $2, 1700000000)
		`, id, status)
		return err
	}
	t.Cleanup(func() {
		_, _ = Pool.Exec(context.Background(), `DELETE FROM invoices WHERE id IN ('status-check-valid', 'status-check-invalid')`)
	})

	if err := insert("status-check-valid", "Created"); err != nil {
		t.Fatalf("valid status rejected: %v", err)
	}
	if err := insert("status-check-invalid", "NotAState"); err == nil {
		t.Fatal("malformed status was accepted, want a check-constraint violation")
	}
}
