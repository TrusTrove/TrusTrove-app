package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// Deprecation policy (issue #1257)
//
// A route that is renamed keeps working at its old path until its sunset date.
// While deprecated it answers with:
//
//   - Deprecation: @<unix seconds> (RFC 9745) - when it was deprecated
//   - Sunset: <HTTP-date> (RFC 8594)           - when it will be removed
//   - Link: <successor>; rel="successor-version"
//
// Sunset is at least 6 months after deprecation. See
// docs/developer-guide/indexer-api-reference.md.
var (
	// legacyExposureByIssuerDeprecatedAt is when /pool/exposure-by-issuer was
	// replaced by /pool/exposure/by-issuer, matching /pool/exposure/by-buyer.
	legacyExposureByIssuerDeprecatedAt = time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)
	legacyExposureByIssuerSunset       = time.Date(2027, time.July, 1, 0, 0, 0, 0, time.UTC)
)

const exposureByIssuerSuccessor = "/pool/exposure/by-issuer"

// DeprecatedRoute wraps a handler so every response carries the standard
// Deprecation, Sunset and successor Link headers.
func DeprecatedRoute(deprecatedAt, sunset time.Time, successor string) func(http.Handler) http.Handler {
	deprecation := "@" + strconv.FormatInt(deprecatedAt.Unix(), 10)
	sunsetValue := sunset.UTC().Format(http.TimeFormat)
	link := fmt.Sprintf("<%s>; rel=\"successor-version\"", successor)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hd := w.Header()
			hd.Set("Deprecation", deprecation)
			hd.Set("Sunset", sunsetValue)
			hd.Add("Link", link)
			next.ServeHTTP(w, r)
		})
	}
}
