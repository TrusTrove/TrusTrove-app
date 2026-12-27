package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
)

// maxConfirmationDepth caps INDEXER_CONFIRMATION_DEPTH so a mistyped value
// cannot stall event indexing indefinitely. 20 ledgers is ~100s.
const maxConfirmationDepth = 20

// Accepted ranges for the numeric settings that used to fall back silently to
// their defaults when mistyped (issue #939). Out-of-range values are rejected
// by LoadConfig instead of being accepted or ignored.
const (
	minPollIntervalMs = 100
	maxPollIntervalMs = 3_600_000 // 1 hour
	minJWTExpiryHours = 1
	maxJWTExpiryHours = 720 // 30 days
	minRateLimitRPS   = 1
	maxRateLimitRPS   = 100_000
	// Bounds for the invoice fee margin in basis points (issue #1407).
	defaultInvoiceFeeMarginBps = 1500
	minInvoiceFeeMarginBps     = 0
	maxInvoiceFeeMarginBps     = 10_000
	// minJWTSecretBytes is the minimum JWT secret length outside local
	// development environments (issue #1428).
	minJWTSecretBytes = 32
)

// knownNetworkPassphrases maps known Stellar network names to their canonical
// passphrase (issue #1430). Unknown names are custom networks: LoadConfig warns
// instead of failing, because the operator may be running a private network.
var knownNetworkPassphrases = map[string]string{
	"testnet":   "Test SDF Network ; September 2015",
	"mainnet":   "Public Global Stellar Network ; September 2015",
	"public":    "Public Global Stellar Network ; September 2015",
	"pubnet":    "Public Global Stellar Network ; September 2015",
	"futurenet": "Test SDF Future Network ; October 2022",
}

// isDevelopmentEnv reports whether APP_ENV is one of the local development
// environments allowed to use generated secrets (issue #1429). Every other
// value fails closed.
func isDevelopmentEnv(appEnv string) bool {
	switch appEnv {
	case "development", "dev", "test", "local":
		return true
	default:
		return false
	}
}

func validateContractID(name, value string, invalid *[]string) {
	if value == "" {
		return
	}
	if _, err := strkey.Decode(strkey.VersionByteContract, value); err != nil {
		*invalid = append(*invalid, fmt.Sprintf("%s=%q is not a valid Stellar contract ID (expected 56-character C... strkey)", name, value))
	}
}

func validateAccountID(name, value string, invalid *[]string) {
	if value == "" {
		return
	}
	if value[0] != 'G' {
		*invalid = append(*invalid, fmt.Sprintf("%s=%q is not a valid Stellar account ID (expected 56-character G... strkey)", name, value))
		return
	}
	if _, err := strkey.Decode(strkey.VersionByteAccountID, value); err != nil {
		*invalid = append(*invalid, fmt.Sprintf("%s=%q is not a valid Stellar account ID (expected 56-character G... strkey)", name, value))
	}
}

// parseBoundedInt parses an integer environment value and checks it against
// [min, max]. The error names the variable and the offending value.
func parseBoundedInt(name, raw string, min, max int) (int, error) {
	val, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not a whole number (expected an integer between %d and %d)", name, raw, min, max)
	}
	if val < min || val > max {
		return 0, fmt.Errorf("%s=%d is out of range (expected an integer between %d and %d)", name, val, min, max)
	}
	return val, nil
}

type Config struct {
	StellarNetwork           string
	HorizonURL               string
	SorobanRPCURL            string
	NetworkPassphrase        string
	RegistryContractID       string
	InvoiceContractID        string
	InvoiceFeeMarginBps      int
	PoolContractID           string
	EscrowContractID         string
	USDCIssuer               string
	USDCAssetCode            string
	DatabaseURL              string
	APIPort                  string
	IndexerPollIntervalMs    int
	IndexerConfirmationDepth int
	IndexerMaxLedgerLag      int
	IndexerLagSustain        time.Duration
	JWTSecret                string
	JWTSecretGenerated       bool
	JWTExpiryHours           int
	CORSAllowedOrigins       []string
	CORSMaxAge               int
	AuthNonceStore           string
	TrustedProxyCIDRs        []string
	RateLimitRPS             int
	InvoiceRateLimit         int
	InvoiceRateLimitWindow   time.Duration
	WebhookConcurrency       int
	OperatorToken            string
	WebhookRetentionDays     int
	WebhookRetentionInterval time.Duration
	ServerSeed               string
	ServerSeedGenerated      bool
	SentryDSN                string
	MetricsToken             string
}

func LoadConfig() (*Config, error) {
	// Try loading from parent directories or current directory
	envPaths := []string{"../.env.local", "../.env", ".env.local", ".env"}
	for _, path := range envPaths {
		err := godotenv.Load(path)
		if err == nil {
			slog.Info("loaded env file", "path", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("failed to load env file", "path", path, "error", err)
		}
	}

	missing := make([]string, 0)
	getRequired := func(name string) string {
		value := strings.TrimSpace(os.Getenv(name))
		if value == "" {
			missing = append(missing, name)
		}
		return value
	}

	appEnv := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if appEnv == "" {
		appEnv = "development"
	}

	// Generated secrets are only allowed in local development environments or
	// when explicitly opted in. Every other APP_ENV fails closed (issue #1429).
	allowGeneratedSecrets := isDevelopmentEnv(appEnv) ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("ALLOW_GENERATED_SECRETS")), "true")

	invalid := make([]string, 0)

	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	jwtSecretGenerated := false
	if jwtSecret == "" {
		if !allowGeneratedSecrets {
			missing = append(missing, "JWT_SECRET")
		} else {
			b := make([]byte, 32)
			if _, err := rand.Read(b); err != nil {
				return nil, fmt.Errorf("failed to generate fallback JWT secret: %w", err)
			}
			jwtSecret = hex.EncodeToString(b)
			jwtSecretGenerated = true
		}
	}
	if jwtSecret != "" && !isDevelopmentEnv(appEnv) && len(jwtSecret) < minJWTSecretBytes {
		invalid = append(invalid, fmt.Sprintf("JWT_SECRET is too short for APP_ENV=%q (%d bytes, minimum %d); generate one with: openssl rand -hex 32", appEnv, len(jwtSecret), minJWTSecretBytes))
	}

	serverSeed := strings.TrimSpace(os.Getenv("SERVER_SEED"))
	serverSeedGenerated := false
	if serverSeed == "" {
		if !allowGeneratedSecrets {
			missing = append(missing, "SERVER_SEED")
		} else {
			kp, err := keypair.Random()
			if err != nil {
				return nil, fmt.Errorf("failed to generate fallback server seed: %w", err)
			}
			serverSeed = kp.Seed()
			serverSeedGenerated = true
		}
	}

	boundedInt := func(name string, def, min, max int) int {
		raw := strings.TrimSpace(os.Getenv(name))
		if raw == "" {
			return def
		}
		val, err := parseBoundedInt(name, raw, min, max)
		if err != nil {
			invalid = append(invalid, err.Error())
			return def
		}
		return val
	}

	pollIntervalMs := boundedInt("INDEXER_POLL_INTERVAL_MS", 5000, minPollIntervalMs, maxPollIntervalMs)

	// Reorg buffer for the event listener (issue #882). Clamped so a typo
	// cannot stall indexing indefinitely; 0 explicitly opts out of the buffer.
	confirmationDepth := 3
	if depthStr := strings.TrimSpace(os.Getenv("INDEXER_CONFIRMATION_DEPTH")); depthStr != "" {
		switch val, err := strconv.Atoi(depthStr); {
		case err != nil:
			slog.Warn("INDEXER_CONFIRMATION_DEPTH is not a number; using default", "default", confirmationDepth)
		case val < 0:
			slog.Warn("INDEXER_CONFIRMATION_DEPTH is negative; using default", "default", confirmationDepth)
		case val > maxConfirmationDepth:
			slog.Warn("INDEXER_CONFIRMATION_DEPTH exceeds the maximum; clamping",
				"requested", val, "max", maxConfirmationDepth)
			confirmationDepth = maxConfirmationDepth
		default:
			confirmationDepth = val
		}
	}

	// Readiness lag gate (issue #1261): /ready fails once ledger lag stays above
	// INDEXER_MAX_LEDGER_LAG for INDEXER_LAG_SUSTAIN_SECONDS. 0 disables the gate.
	maxLedgerLag := 100
	if v := strings.TrimSpace(os.Getenv("INDEXER_MAX_LEDGER_LAG")); v != "" {
		if val, err := strconv.Atoi(v); err != nil || val < 0 {
			slog.Warn("INDEXER_MAX_LEDGER_LAG must be a non-negative integer; using default", "default", maxLedgerLag)
		} else {
			maxLedgerLag = val
		}
	}
	lagSustain := 60 * time.Second
	if v := strings.TrimSpace(os.Getenv("INDEXER_LAG_SUSTAIN_SECONDS")); v != "" {
		if val, err := strconv.Atoi(v); err != nil || val < 0 {
			slog.Warn("INDEXER_LAG_SUSTAIN_SECONDS must be a non-negative integer; using default", "default", int(lagSustain/time.Second))
		} else {
			lagSustain = time.Duration(val) * time.Second
		}
	}

	jwtExpiryHours := boundedInt("JWT_EXPIRY_HOURS", 24, minJWTExpiryHours, maxJWTExpiryHours)

	apiPort := strings.TrimSpace(os.Getenv("API_PORT"))
	if apiPort == "" {
		apiPort = strings.TrimSpace(os.Getenv("PORT")) // Render provides PORT automatically
	}
	if apiPort == "" {
		apiPort = "8080"
	}

	originsStr := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))
	if originsStr == "" {
		originsStr = strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS"))
	}
	var corsOrigins []string
	if originsStr != "" {
		for _, origin := range strings.Split(originsStr, ",") {
			origin = strings.TrimSpace(origin)
			if origin != "" {
				corsOrigins = append(corsOrigins, origin)
			}
		}
	}
	if len(corsOrigins) == 0 {
		corsOrigins = []string{"http://localhost:3000"}
	}

	corsMaxAge := boundedInt("CORS_MAX_AGE", 600, 0, 86400)

	authNonceStore := strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_NONCE_STORE")))
	if authNonceStore == "" {
		authNonceStore = "memory"
	}
	if authNonceStore != "memory" && authNonceStore != "postgres" {
		invalid = append(invalid, fmt.Sprintf("AUTH_NONCE_STORE=%q is invalid (expected \"memory\" or \"postgres\")", authNonceStore))
	}

	trustedProxyCIDRs := strings.TrimSpace(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if trustedProxyCIDRs == "" {
		trustedProxyCIDRs = "127.0.0.1/32,::1/128"
	}
	var trustedProxyList []string
	for _, cidr := range strings.Split(trustedProxyCIDRs, ",") {
		cidr = strings.TrimSpace(cidr)
		if cidr == "" {
			continue
		}
		trustedProxyList = append(trustedProxyList, cidr)
	}

	rateLimitRPS := boundedInt("RATE_LIMIT_RPS", 10, minRateLimitRPS, maxRateLimitRPS)
	invoiceFeeMarginBps := boundedInt("INVOICE_FEE_MARGIN_BPS", defaultInvoiceFeeMarginBps, minInvoiceFeeMarginBps, maxInvoiceFeeMarginBps)

	invoiceRateLimit := 5
	if limitStr := os.Getenv("INVOICE_RATE_LIMIT"); limitStr != "" {
		if val, err := strconv.Atoi(limitStr); err == nil && val > 0 {
			invoiceRateLimit = val
		}
	}

	invoiceRateLimitWindow := time.Hour
	if windowStr := strings.TrimSpace(os.Getenv("INVOICE_RATE_LIMIT_WINDOW")); windowStr != "" {
		if val, err := time.ParseDuration(windowStr); err == nil && val > 0 {
			invoiceRateLimitWindow = val
		}
	}

	// Number of webhook deliveries attempted in parallel per batch. Keeping the
	// default small avoids overwhelming subscriber endpoints that rate limit
	// their inbound traffic.
	webhookConcurrency := 8
	if concurrencyStr := os.Getenv("WEBHOOK_WORKER_CONCURRENCY"); concurrencyStr != "" {
		if val, err := strconv.Atoi(concurrencyStr); err == nil && val > 0 {
			webhookConcurrency = val
		}
	}

	webhookRetentionDays := 0
	if v := strings.TrimSpace(os.Getenv("WEBHOOK_RETENTION_DAYS")); v != "" {
		if val, err := strconv.Atoi(v); err == nil && val > 0 {
			webhookRetentionDays = val
		}
	}
	webhookRetentionInterval := 24 * time.Hour
	if v := strings.TrimSpace(os.Getenv("WEBHOOK_RETENTION_INTERVAL")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= time.Minute {
			webhookRetentionInterval = d
		}
	}

	cfg := &Config{
		StellarNetwork:           getRequired("STELLAR_NETWORK"),
		HorizonURL:               getRequired("HORIZON_URL"),
		SorobanRPCURL:            getRequired("SOROBAN_RPC_URL"),
		NetworkPassphrase:        getRequired("NETWORK_PASSPHRASE"),
		RegistryContractID:       getRequired("REGISTRY_CONTRACT_ID"),
		InvoiceContractID:        getRequired("INVOICE_CONTRACT_ID"),
		InvoiceFeeMarginBps:      invoiceFeeMarginBps,
		PoolContractID:           getRequired("POOL_CONTRACT_ID"),
		EscrowContractID:         getRequired("ESCROW_CONTRACT_ID"),
		USDCIssuer:               getRequired("USDC_ISSUER"),
		USDCAssetCode:            getRequired("USDC_ASSET_CODE"),
		DatabaseURL:              getRequired("DATABASE_URL"),
		APIPort:                  apiPort,
		IndexerPollIntervalMs:    pollIntervalMs,
		IndexerConfirmationDepth: confirmationDepth,
		IndexerMaxLedgerLag:      maxLedgerLag,
		IndexerLagSustain:        lagSustain,
		JWTSecret:                jwtSecret,
		JWTSecretGenerated:       jwtSecretGenerated,
		JWTExpiryHours:           jwtExpiryHours,
		CORSAllowedOrigins:       corsOrigins,
		CORSMaxAge:               corsMaxAge,
		AuthNonceStore:           authNonceStore,
		TrustedProxyCIDRs:        trustedProxyList,
		RateLimitRPS:             rateLimitRPS,
		InvoiceRateLimit:         invoiceRateLimit,
		InvoiceRateLimitWindow:   invoiceRateLimitWindow,
		WebhookConcurrency:       webhookConcurrency,
		OperatorToken:            strings.TrimSpace(os.Getenv("OPERATOR_TOKEN")),
		WebhookRetentionDays:     webhookRetentionDays,
		WebhookRetentionInterval: webhookRetentionInterval,
		ServerSeed:               serverSeed,
		ServerSeedGenerated:      serverSeedGenerated,
		SentryDSN:                strings.TrimSpace(os.Getenv("SENTRY_DSN")),
		MetricsToken:             strings.TrimSpace(os.Getenv("METRICS_TOKEN")),
	}

	stellarNetwork := strings.ToLower(cfg.StellarNetwork)
	validateContractID("REGISTRY_CONTRACT_ID", cfg.RegistryContractID, &invalid)
	validateContractID("INVOICE_CONTRACT_ID", cfg.InvoiceContractID, &invalid)
	validateContractID("POOL_CONTRACT_ID", cfg.PoolContractID, &invalid)
	validateContractID("ESCROW_CONTRACT_ID", cfg.EscrowContractID, &invalid)
	validateAccountID("USDC_ISSUER", cfg.USDCIssuer, &invalid)
	if cfg.NetworkPassphrase != "" && stellarNetwork != "" {
		if expected, ok := knownNetworkPassphrases[stellarNetwork]; ok {
			if cfg.NetworkPassphrase != expected {
				invalid = append(invalid, fmt.Sprintf("NETWORK_PASSPHRASE=%q does not match STELLAR_NETWORK=%q (expected %q)", cfg.NetworkPassphrase, cfg.StellarNetwork, expected))
			}
		} else {
			slog.Warn("STELLAR_NETWORK is not a known network; cannot verify NETWORK_PASSPHRASE", "network", cfg.StellarNetwork)
		}
	}

	if len(invalid) > 0 {
		return nil, fmt.Errorf("invalid environment variables: %s; see docs/developer-guide/environment-variables.md", strings.Join(invalid, "; "))
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required environment variables: %s; see .env.example", strings.Join(missing, ", "))
	}

	return cfg, nil
}
