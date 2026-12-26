package api

import "context"

type ctxKey int

const (
	userAddressKey ctxKey = iota
	tokenSessionKey
)

// WithUserAddress returns a copy of parent context with the user address attached.
func WithUserAddress(ctx context.Context, addr string) context.Context {
	return context.WithValue(ctx, userAddressKey, addr)
}

// GetUserAddress extracts the user address from context if present and valid.
func GetUserAddress(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	addr, ok := ctx.Value(userAddressKey).(string)
	return addr, ok
}

// TokenSession is the validated, non-sensitive claim set of a bearer token.
// IssuedAt and Expiry are Unix seconds; zero means the claim was absent.
type TokenSession struct {
	Subject  string
	IssuedAt int64
	Expiry   int64
}

// WithTokenSession returns a copy of parent with the validated token claims attached.
func WithTokenSession(ctx context.Context, s TokenSession) context.Context {
	return context.WithValue(ctx, tokenSessionKey, s)
}

// GetTokenSession extracts the validated token claims from context if present.
func GetTokenSession(ctx context.Context) (TokenSession, bool) {
	if ctx == nil {
		return TokenSession{}, false
	}
	s, ok := ctx.Value(tokenSessionKey).(TokenSession)
	return s, ok
}
