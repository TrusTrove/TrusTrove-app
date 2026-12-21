package api

import (
	"strings"
	"testing"
)

func TestPrivacyAndDataRetentionInventoryDoc(t *testing.T) {
	doc := readDoc(t, "privacy/data-retention-inventory.md")

	requireContains(t, doc,
		"# Privacy and Data-Retention Inventory",
		"On-Chain",
		"Indexer Database",
		"Browser Storage",
		"Operational Logs",
		"Retention Period",
		"Owner",
		"Deletion Constraints",
		"Empty State / Boundary Handling",
	)

	if !strings.Contains(doc, "Permanent") {
		t.Error("expected permanent on-chain retention note")
	}
}
