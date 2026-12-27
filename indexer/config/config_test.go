package config

import (
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
)

var configEnvNames = []string{
	"APP_ENV",
	"ALLOW_GENERATED_SECRETS",
	"STELLAR_NETWORK",
	"HORIZON_URL",
	"SOROBAN_RPC_URL",
	"NETWORK_PASSPHRASE",
	"REGISTRY_CONTRACT_ID",
	"INVOICE_CONTRACT_ID",
	"POOL_CONTRACT_ID",
	"ESCROW_CONTRACT_ID",
	"USDC_ISSUER",
	"USDC_ASSET_CODE",
	"DATABASE_URL",
	"JWT_SECRET",
	"SERVER_SEED",
	"INDEXER_POLL_INTERVAL_MS",
	"INDEXER_CONFIRMATION_DEPTH",
	"JWT_EXPIRY_HOURS",
	"API_PORT",
	"PORT",
	"ALLOWED_ORIGINS",
	"CORS_ALLOWED_ORIGINS",
	"CORS_MAX_AGE",
	"AUTH_NONCE_STORE",
	"TRUSTED_PROXY_CIDRS",
	"RATE_LIMIT_RPS",
	"INVOICE_FEE_MARGIN_BPS",
	"WEBHOOK_WORKER_CONCURRENCY",
	"WEBHOOK_MAX_SUBSCRIPTIONS_PER_USER",
	"SENTRY_DSN",
}

func setConfigEnv(t *testing.T, values map[string]string) {
	t.Helper()
	for _, name := range configEnvNames {
		t.Setenv(name, values[name])
	}
}

func testStrkey(version strkey.VersionByte, fill byte) string {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = fill + byte(i)
	}
	encoded, err := strkey.Encode(version, raw)
	if err != nil {
		panic(err)
	}
	return encoded
}

func requiredConfigEnv() map[string]string {
	return map[string]string{
		"STELLAR_NETWORK":      "testnet",
		"HORIZON_URL":          "https://horizon.example",
		"SOROBAN_RPC_URL":      "https://rpc.example",
		"NETWORK_PASSPHRASE":   "Test SDF Network ; September 2015",
		"REGISTRY_CONTRACT_ID": testStrkey(strkey.VersionByteContract, 1),
		"INVOICE_CONTRACT_ID":  testStrkey(strkey.VersionByteContract, 2),
		"POOL_CONTRACT_ID":     testStrkey(strkey.VersionByteContract, 3),
		"ESCROW_CONTRACT_ID":   testStrkey(strkey.VersionByteContract, 4),
		"USDC_ISSUER":          testStrkey(strkey.VersionByteAccountID, 5),
		"USDC_ASSET_CODE":      "USDC",
		"DATABASE_URL":         "postgres://localhost/test",
	}
}

// TestLoadConfigWebhookConcurrency covers the pool size setting added for
// webhook issue #933: it must be configurable, and unusable values must not be
// able to ask for a zero (or negative) pool.
func TestLoadConfigWebhookConcurrency(t *testing.T) {
	cases := []struct {
		value string
		want  int
	}{
		{"", 8},
		{"1", 1},
		{"32", 32},
		{"0", 8},
		{"-4", 8},
		{"not-a-number", 8},
	}

	for _, tc := range cases {
		name := tc.value
		if name == "" {
			name = "unset"
		}
		t.Run(name, func(t *testing.T) {
			env := requiredConfigEnv()
			env["WEBHOOK_WORKER_CONCURRENCY"] = tc.value
			setConfigEnv(t, env)

			cfg, err := LoadConfig()
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			if cfg.WebhookConcurrency != tc.want {
				t.Errorf("WebhookConcurrency = %d, want %d for WEBHOOK_WORKER_CONCURRENCY=%q", cfg.WebhookConcurrency, tc.want, tc.value)
			}
		})
	}
}

// TestLoadConfigIndexerConfirmationDepth covers the reorg buffer setting
// added for issue #882: it defaults to 3, accepts an explicit opt-out (0),
// and unusable values must not be able to stall indexing indefinitely.
func TestLoadConfigIndexerConfirmationDepth(t *testing.T) {
	cases := []struct {
		value string
		want  int
	}{
		{"", 3},
		{"0", 0},
		{"5", 5},
		{"100", maxConfirmationDepth},
		{"-2", 3},
		{"not-a-number", 3},
	}

	for _, tc := range cases {
		name := tc.value
		if name == "" {
			name = "unset"
		}
		t.Run(name, func(t *testing.T) {
			env := requiredConfigEnv()
			env["INDEXER_CONFIRMATION_DEPTH"] = tc.value
			setConfigEnv(t, env)

			cfg, err := LoadConfig()
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			if cfg.IndexerConfirmationDepth != tc.want {
				t.Errorf("IndexerConfirmationDepth = %d, want %d for INDEXER_CONFIRMATION_DEPTH=%q",
					cfg.IndexerConfirmationDepth, tc.want, tc.value)
			}
		})
	}
}

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		check   func(t *testing.T, cfg *Config)
		wantErr string
	}{
		{
			name: "explicit values",
			env: func() map[string]string {
				env := requiredConfigEnv()
				env["APP_ENV"] = "production"
				env["JWT_SECRET"] = "0123456789abcdef0123456789abcdef"

				env["SERVER_SEED"] = "SAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF"
				env["INDEXER_POLL_INTERVAL_MS"] = "2500"
				env["JWT_EXPIRY_HOURS"] = "12"
				env["API_PORT"] = "9000"
				env["ALLOWED_ORIGINS"] = " https://app.example,https://admin.example, "
				env["TRUSTED_PROXY_CIDRS"] = "10.0.0.0/8, 127.0.0.1/32"
				env["RATE_LIMIT_RPS"] = "25"
				env["INVOICE_FEE_MARGIN_BPS"] = "2500"
				env["WEBHOOK_WORKER_CONCURRENCY"] = "3"
				env["SENTRY_DSN"] = " https://examplePublicKey@o0.ingest.sentry.io/0 "
				return env
			}(),
			check: func(t *testing.T, cfg *Config) {
				if cfg.JWTSecret != "0123456789abcdef0123456789abcdef" || cfg.JWTSecretGenerated {
					t.Errorf("JWT secret = %q, generated = %v; want configured secret and false", cfg.JWTSecret, cfg.JWTSecretGenerated)
				}
				if cfg.ServerSeedGenerated || cfg.ServerSeed == "" {
					t.Errorf("server seed generated = %v, seed = %q; want configured seed and false", cfg.ServerSeedGenerated, cfg.ServerSeed)
				}
				if cfg.IndexerPollIntervalMs != 2500 || cfg.JWTExpiryHours != 12 || cfg.APIPort != "9000" || cfg.RateLimitRPS != 25 {
					t.Errorf("parsed settings = (%d, %d, %q, %d); want (2500, 12, 9000, 25)", cfg.IndexerPollIntervalMs, cfg.JWTExpiryHours, cfg.APIPort, cfg.RateLimitRPS)
				}
				if cfg.InvoiceFeeMarginBps != 2500 {
					t.Errorf("InvoiceFeeMarginBps = %d; want 2500 from INVOICE_FEE_MARGIN_BPS", cfg.InvoiceFeeMarginBps)
				}
				if cfg.WebhookConcurrency != 3 {
					t.Errorf("WebhookConcurrency = %d; want 3 from WEBHOOK_WORKER_CONCURRENCY", cfg.WebhookConcurrency)
				}
				wantOrigins := []string{"https://app.example", "https://admin.example"}
				if strings.Join(cfg.CORSAllowedOrigins, ",") != strings.Join(wantOrigins, ",") {
					t.Errorf("origins = %v, want %v", cfg.CORSAllowedOrigins, wantOrigins)
				}
				wantTrusted := []string{"10.0.0.0/8", "127.0.0.1/32"}
				if strings.Join(cfg.TrustedProxyCIDRs, ",") != strings.Join(wantTrusted, ",") {
					t.Errorf("trusted proxies = %v, want %v", cfg.TrustedProxyCIDRs, wantTrusted)
				}
				if cfg.SentryDSN != "https://examplePublicKey@o0.ingest.sentry.io/0" {
					t.Errorf("SentryDSN = %q, want trimmed configured DSN", cfg.SentryDSN)
				}
			},
		},
		{
			name: "development defaults and generated secrets",
			env:  requiredConfigEnv(),
			check: func(t *testing.T, cfg *Config) {
				if !cfg.JWTSecretGenerated || len(cfg.JWTSecret) != 64 {
					t.Errorf("JWT fallback = (%q, %v); want 64-character generated secret", cfg.JWTSecret, cfg.JWTSecretGenerated)
				}
				if _, err := keypair.Parse(cfg.ServerSeed); err != nil || !cfg.ServerSeedGenerated {
					t.Errorf("server seed = (%q, %v); want valid generated seed", cfg.ServerSeed, cfg.ServerSeedGenerated)
				}
				if cfg.IndexerPollIntervalMs != 5000 || cfg.JWTExpiryHours != 24 || cfg.APIPort != "8080" || cfg.RateLimitRPS != 10 {
					t.Errorf("defaults = (%d, %d, %q, %d); want (5000, 24, 8080, 10)", cfg.IndexerPollIntervalMs, cfg.JWTExpiryHours, cfg.APIPort, cfg.RateLimitRPS)
				}
				if cfg.InvoiceFeeMarginBps != 1500 {
					t.Errorf("InvoiceFeeMarginBps = %d; want default 1500", cfg.InvoiceFeeMarginBps)
				}
				if cfg.WebhookConcurrency != 8 {
					t.Errorf("WebhookConcurrency = %d; want the documented default of 8", cfg.WebhookConcurrency)
				}
				if len(cfg.CORSAllowedOrigins) != 1 || cfg.CORSAllowedOrigins[0] != "http://localhost:3000" {
					t.Errorf("default origins = %v, want localhost origin", cfg.CORSAllowedOrigins)
				}
				wantTrusted := []string{"127.0.0.1/32", "::1/128"}
				if strings.Join(cfg.TrustedProxyCIDRs, ",") != strings.Join(wantTrusted, ",") {
					t.Errorf("default trusted proxies = %v, want %v", cfg.TrustedProxyCIDRs, wantTrusted)
				}
				if cfg.SentryDSN != "" {
					t.Errorf("SentryDSN = %q, want empty when unset", cfg.SentryDSN)
				}
			},
		},
		{
			name:    "production rejects missing required values",
			env:     map[string]string{"APP_ENV": "production"},
			wantErr: "missing required environment variables",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfigEnv(t, tt.env)

			cfg, err := LoadConfig()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("LoadConfig error = %v, want error containing %q", err, tt.wantErr)
				}
				if cfg != nil {
					t.Fatalf("LoadConfig config = %+v, want nil on error", cfg)
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			tt.check(t, cfg)
		})
	}
}

// TestLoadConfigRejectsInvalidNumericEnv covers issue #939: mistyped or
// out-of-range numeric settings must fail loudly, naming the variable and the
// value, instead of silently falling back to a default.
func TestLoadConfigRejectsInvalidNumericEnv(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"INDEXER_POLL_INTERVAL_MS", "5s"},
		{"INDEXER_POLL_INTERVAL_MS", "0"},
		{"INDEXER_POLL_INTERVAL_MS", "-5"},
		{"INDEXER_POLL_INTERVAL_MS", "99"},
		{"INDEXER_POLL_INTERVAL_MS", "3600001"},
		{"JWT_EXPIRY_HOURS", "24h"},
		{"JWT_EXPIRY_HOURS", "0"},
		{"JWT_EXPIRY_HOURS", "-1"},
		{"JWT_EXPIRY_HOURS", "721"},
		{"RATE_LIMIT_RPS", "fast"},
		{"RATE_LIMIT_RPS", "0"},
		{"RATE_LIMIT_RPS", "-3"},
		{"RATE_LIMIT_RPS", "100001"},
		{"INVOICE_FEE_MARGIN_BPS", "15%"},
		{"INVOICE_FEE_MARGIN_BPS", "-1"},
		{"INVOICE_FEE_MARGIN_BPS", "10001"},
	}
	for _, tc := range cases {
		t.Run(tc.name+"="+tc.value, func(t *testing.T) {
			env := requiredConfigEnv()
			env[tc.name] = tc.value
			setConfigEnv(t, env)

			cfg, err := LoadConfig()
			if err == nil {
				t.Fatalf("LoadConfig accepted %s=%q; want an error", tc.name, tc.value)
			}
			if cfg != nil {
				t.Fatalf("LoadConfig config = %+v, want nil on error", cfg)
			}
			if !strings.Contains(err.Error(), tc.name) {
				t.Errorf("error %q does not name the variable %s", err, tc.name)
			}
		})
	}
}

// TestLoadConfigAcceptsNumericEnvBounds checks that the documented inclusive
// bounds are accepted.
func TestLoadConfigAcceptsNumericEnvBounds(t *testing.T) {
	cases := []struct {
		name  string
		value string
		get   func(*Config) int
		want  int
	}{
		{"INDEXER_POLL_INTERVAL_MS", "100", func(c *Config) int { return c.IndexerPollIntervalMs }, 100},
		{"INDEXER_POLL_INTERVAL_MS", "3600000", func(c *Config) int { return c.IndexerPollIntervalMs }, 3600000},
		{"JWT_EXPIRY_HOURS", "1", func(c *Config) int { return c.JWTExpiryHours }, 1},
		{"JWT_EXPIRY_HOURS", "720", func(c *Config) int { return c.JWTExpiryHours }, 720},
		{"RATE_LIMIT_RPS", "1", func(c *Config) int { return c.RateLimitRPS }, 1},
		{"RATE_LIMIT_RPS", " 100000 ", func(c *Config) int { return c.RateLimitRPS }, 100000},
		{"INVOICE_FEE_MARGIN_BPS", "0", func(c *Config) int { return c.InvoiceFeeMarginBps }, 0},
		{"INVOICE_FEE_MARGIN_BPS", "10000", func(c *Config) int { return c.InvoiceFeeMarginBps }, 10000},
	}
	for _, tc := range cases {
		t.Run(tc.name+"="+tc.value, func(t *testing.T) {
			env := requiredConfigEnv()
			env[tc.name] = tc.value
			setConfigEnv(t, env)

			cfg, err := LoadConfig()
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			if got := tc.get(cfg); got != tc.want {
				t.Errorf("%s = %d, want %d", tc.name, got, tc.want)
			}
		})
	}
}

// TestLoadConfigCORSMaxAgeAndNonceStore covers the settings added for issues
// #1432 and #1435.
func TestLoadConfigCORSMaxAgeAndNonceStore(t *testing.T) {
	env := requiredConfigEnv()
	setConfigEnv(t, env)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig defaults: %v", err)
	}
	if cfg.CORSMaxAge != 600 {
		t.Errorf("default CORSMaxAge = %d, want 600", cfg.CORSMaxAge)
	}
	if cfg.AuthNonceStore != "memory" {
		t.Errorf("default AuthNonceStore = %q, want memory", cfg.AuthNonceStore)
	}

	env["CORS_MAX_AGE"] = "120"
	env["AUTH_NONCE_STORE"] = " Postgres "
	setConfigEnv(t, env)
	cfg, err = LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig explicit: %v", err)
	}
	if cfg.CORSMaxAge != 120 {
		t.Errorf("CORSMaxAge = %d, want 120", cfg.CORSMaxAge)
	}
	if cfg.AuthNonceStore != "postgres" {
		t.Errorf("AuthNonceStore = %q, want postgres", cfg.AuthNonceStore)
	}

	env["AUTH_NONCE_STORE"] = "redis"
	setConfigEnv(t, env)
	if _, err := LoadConfig(); err == nil || !strings.Contains(err.Error(), "AUTH_NONCE_STORE") {
		t.Fatalf("expected invalid AUTH_NONCE_STORE error, got %v", err)
	}
}

// TestLoadConfigReportsEveryInvalidNumericEnv makes sure one bad value does
// not hide another.
func TestLoadConfigReportsEveryInvalidNumericEnv(t *testing.T) {
	env := requiredConfigEnv()
	env["INDEXER_POLL_INTERVAL_MS"] = "5s"
	env["JWT_EXPIRY_HOURS"] = "0"
	setConfigEnv(t, env)

	_, err := LoadConfig()
	if err == nil {
		t.Fatal("LoadConfig accepted invalid values")
	}
	for _, want := range []string{"INDEXER_POLL_INTERVAL_MS", `"5s"`, "JWT_EXPIRY_HOURS"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

// TestLoadConfigRequiresLongJWTSecretInProduction covers #1428: a production
// JWT_SECRET shorter than 32 bytes must fail startup, while a 32-byte secret
// and the development fallback are accepted.
func TestLoadConfigRequiresLongJWTSecretInProduction(t *testing.T) {
	t.Run("production rejects short secret", func(t *testing.T) {
		env := requiredConfigEnv()
		env["APP_ENV"] = "production"
		env["JWT_SECRET"] = "short-secret"
		env["SERVER_SEED"] = "SAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF"
		setConfigEnv(t, env)

		cfg, err := LoadConfig()
		if err == nil {
			t.Fatalf("LoadConfig accepted a short production JWT_SECRET; config = %+v", cfg)
		}
		if cfg != nil {
			t.Fatalf("LoadConfig config = %+v, want nil on error", cfg)
		}
		for _, want := range []string{"JWT_SECRET", "32", "openssl rand -hex 32"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %s", err, want)
			}
		}
	})

	t.Run("production accepts 32-byte secret", func(t *testing.T) {
		env := requiredConfigEnv()
		env["APP_ENV"] = "production"
		env["JWT_SECRET"] = strings.Repeat("a", 32)
		env["SERVER_SEED"] = "SAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF"
		setConfigEnv(t, env)

		if _, err := LoadConfig(); err != nil {
			t.Fatalf("LoadConfig rejected a 32-byte production JWT_SECRET: %v", err)
		}
	})

	t.Run("development keeps generated fallback", func(t *testing.T) {
		env := requiredConfigEnv()
		env["APP_ENV"] = "development"
		setConfigEnv(t, env)

		cfg, err := LoadConfig()
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if !cfg.JWTSecretGenerated || len(cfg.JWTSecret) != 64 {
			t.Errorf("JWT fallback = (%q, %v); want 64-character generated secret", cfg.JWTSecret, cfg.JWTSecretGenerated)
		}
	})
}

// TestLoadConfigFailsClosedForNonDevelopmentAppEnv covers #1429: unknown or
// production-like APP_ENV values must require secrets unless generation is
// explicitly allowed.
func TestLoadConfigFailsClosedForNonDevelopmentAppEnv(t *testing.T) {
	t.Run("staging without secrets fails", func(t *testing.T) {
		env := requiredConfigEnv()
		env["APP_ENV"] = "staging"
		setConfigEnv(t, env)

		cfg, err := LoadConfig()
		if err == nil {
			t.Fatalf("LoadConfig accepted APP_ENV=staging without secrets; config = %+v", cfg)
		}
		if cfg != nil {
			t.Fatalf("LoadConfig config = %+v, want nil on error", cfg)
		}
		for _, want := range []string{"missing required environment variables", "JWT_SECRET", "SERVER_SEED"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %s", err, want)
			}
		}
	})

	t.Run("development keeps fallback", func(t *testing.T) {
		env := requiredConfigEnv()
		env["APP_ENV"] = "development"
		setConfigEnv(t, env)

		cfg, err := LoadConfig()
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if !cfg.JWTSecretGenerated || !cfg.ServerSeedGenerated {
			t.Errorf("generated secrets = (%v, %v); want both generated in development", cfg.JWTSecretGenerated, cfg.ServerSeedGenerated)
		}
	})

	t.Run("explicit ALLOW_GENERATED_SECRETS=true permits generation", func(t *testing.T) {
		env := requiredConfigEnv()
		env["APP_ENV"] = "staging"
		env["ALLOW_GENERATED_SECRETS"] = "true"
		setConfigEnv(t, env)

		cfg, err := LoadConfig()
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if !cfg.JWTSecretGenerated || !cfg.ServerSeedGenerated {
			t.Errorf("generated secrets = (%v, %v); want both generated with ALLOW_GENERATED_SECRETS=true", cfg.JWTSecretGenerated, cfg.ServerSeedGenerated)
		}
	})
}

// TestLoadConfigValidatesContractIDsIssuerAndNetwork covers #1430: bad contract
// IDs, a bad USDC issuer, and a network/passphrase mismatch fail startup, and
// all problems are reported in one error.
func TestLoadConfigValidatesContractIDsIssuerAndNetwork(t *testing.T) {
	t.Run("each invalid contract id names the variable", func(t *testing.T) {
		cases := []string{"REGISTRY_CONTRACT_ID", "INVOICE_CONTRACT_ID", "POOL_CONTRACT_ID", "ESCROW_CONTRACT_ID"}
		for _, name := range cases {
			t.Run(name, func(t *testing.T) {
				env := requiredConfigEnv()
				env[name] = "not-a-contract-id"
				setConfigEnv(t, env)

				cfg, err := LoadConfig()
				if err == nil {
					t.Fatalf("LoadConfig accepted invalid %s; config = %+v", name, cfg)
				}
				if cfg != nil {
					t.Fatalf("LoadConfig config = %+v, want nil on error", cfg)
				}
				if !strings.Contains(err.Error(), name) {
					t.Errorf("error %q does not name the variable %s", err, name)
				}
			})
		}
	})

	t.Run("bad USDC issuer fails", func(t *testing.T) {
		env := requiredConfigEnv()
		env["USDC_ISSUER"] = "not-an-issuer"
		setConfigEnv(t, env)

		cfg, err := LoadConfig()
		if err == nil {
			t.Fatalf("LoadConfig accepted an invalid USDC_ISSUER; config = %+v", cfg)
		}
		if cfg != nil {
			t.Fatalf("LoadConfig config = %+v, want nil on error", cfg)
		}
		if !strings.Contains(err.Error(), "USDC_ISSUER") {
			t.Errorf("error %q does not name USDC_ISSUER", err)
		}
	})

	t.Run("mismatched passphrase fails", func(t *testing.T) {
		env := requiredConfigEnv()
		env["STELLAR_NETWORK"] = "testnet"
		env["NETWORK_PASSPHRASE"] = "Public Global Stellar Network ; September 2015"
		setConfigEnv(t, env)

		cfg, err := LoadConfig()
		if err == nil {
			t.Fatalf("LoadConfig accepted a mismatched NETWORK_PASSPHRASE; config = %+v", cfg)
		}
		if cfg != nil {
			t.Fatalf("LoadConfig config = %+v, want nil on error", cfg)
		}
		for _, want := range []string{"NETWORK_PASSPHRASE", "STELLAR_NETWORK"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %s", err, want)
			}
		}
	})

	t.Run("custom network allows custom passphrase with warning", func(t *testing.T) {
		env := requiredConfigEnv()
		env["STELLAR_NETWORK"] = "customnet"
		env["NETWORK_PASSPHRASE"] = "My Custom Network ; 2024"
		setConfigEnv(t, env)

		if _, err := LoadConfig(); err != nil {
			t.Fatalf("LoadConfig rejected a custom network passphrase: %v", err)
		}
	})

	t.Run("all problems reported in one error", func(t *testing.T) {
		env := requiredConfigEnv()
		env["REGISTRY_CONTRACT_ID"] = "bad-registry"
		env["USDC_ISSUER"] = "bad-issuer"
		env["NETWORK_PASSPHRASE"] = "wrong passphrase"
		setConfigEnv(t, env)

		// Pin known network name that a previous subtest may have changed.
		t.Setenv("STELLAR_NETWORK", "testnet")

		_, err := LoadConfig()
		if err == nil {
			t.Fatal("LoadConfig accepted multiple invalid values")
		}
		for _, want := range []string{"REGISTRY_CONTRACT_ID", "USDC_ISSUER", "NETWORK_PASSPHRASE"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %s", err, want)
			}
		}
	})
}
