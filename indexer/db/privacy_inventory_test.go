package db

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const privacyInventoryPath = "../../docs/privacy/data-retention-inventory.md"

var createTableRE = regexp.MustCompile(`(?i)CREATE TABLE(?: IF NOT EXISTS)?\s+([a-z_][a-z0-9_]*)`)

// Every table a migration creates must appear in the privacy and retention
// inventory, so a new table cannot ship without an owner and retention entry.
func TestPrivacyInventoryCoversEveryMigrationTable(t *testing.T) {
	doc, err := os.ReadFile(privacyInventoryPath)
	if err != nil {
		t.Fatalf("read privacy inventory: %v", err)
	}
	text := string(doc)

	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	tables := map[string]bool{}
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		for _, m := range createTableRE.FindAllStringSubmatch(string(sql), -1) {
			tables[m[1]] = true
		}
	}
	if len(tables) == 0 {
		t.Fatal("found no CREATE TABLE statements; the matcher is broken")
	}
	for table := range tables {
		if !strings.Contains(text, "`"+table+"`") {
			t.Errorf("table %q is created by a migration but missing from %s", table, privacyInventoryPath)
		}
	}
}

// The inventory must keep covering each category the issue asks for, and state
// retention, owner and deletion constraints.
func TestPrivacyInventoryHasRequiredSections(t *testing.T) {
	doc, err := os.ReadFile(privacyInventoryPath)
	if err != nil {
		t.Fatalf("read privacy inventory: %v", err)
	}
	text := string(doc)
	for _, want := range []string{
		"## 1. On-chain",
		"## 2. Indexer database",
		"## 3. Webhook data",
		"## 4. Logs and metrics",
		"## 5. Browser storage",
		"Owner",
		"Retention",
		"Deletion constraint",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("privacy inventory is missing %q", want)
		}
	}
}
