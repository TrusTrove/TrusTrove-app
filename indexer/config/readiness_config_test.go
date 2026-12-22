package config

import (
	"testing"
	"time"
)

func TestLoadConfigReadinessLagGate(t *testing.T) {
	cases := []struct {
		name        string
		maxLag      string
		sustain     string
		wantMax     int
		wantSustain time.Duration
	}{
		{"defaults", "", "", 100, 60 * time.Second},
		{"custom", "25", "15", 25, 15 * time.Second},
		{"zero disables gate", "0", "0", 0, 0},
		{"negative falls back", "-1", "-5", 100, 60 * time.Second},
		{"garbage falls back", "lots", "soon", 100, 60 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := requiredConfigEnv()
			setConfigEnv(t, env)
			t.Setenv("INDEXER_MAX_LEDGER_LAG", tc.maxLag)
			t.Setenv("INDEXER_LAG_SUSTAIN_SECONDS", tc.sustain)

			cfg, err := LoadConfig()
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			if cfg.IndexerMaxLedgerLag != tc.wantMax {
				t.Errorf("IndexerMaxLedgerLag = %d, want %d", cfg.IndexerMaxLedgerLag, tc.wantMax)
			}
			if cfg.IndexerLagSustain != tc.wantSustain {
				t.Errorf("IndexerLagSustain = %s, want %s", cfg.IndexerLagSustain, tc.wantSustain)
			}
		})
	}
}
