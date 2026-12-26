package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"trusttrove/indexer/db"
)

func verifyRequest(t *testing.T, h *APIHandler, id string, withAddr bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/"+id+"/verify", nil)
	if withAddr {
		req = req.WithContext(WithUserAddress(req.Context(), "GADDR..."))
	}
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleVerifyWebhook(w, req)
	return w
}

func TestHandleVerifyWebhook(t *testing.T) {
	h := newTestHandler(t)
	id := uuid.MustParse("00000000-0000-0000-0000-0000000000a1")

	origSub, origSend, origMark := getWebhookSubByOwner, sendWebhookChallenge, markWebhookVerified
	defer func() { getWebhookSubByOwner, sendWebhookChallenge, markWebhookVerified = origSub, origSend, origMark }()

	verifiedAt := time.Now()
	var stored *db.WebhookSubscription
	getWebhookSubByOwner = func(ctx context.Context, gotID uuid.UUID, userAddr string) (*db.WebhookSubscription, bool, error) {
		if gotID == id && userAddr == "GADDR..." {
			return stored, true, nil
		}
		return nil, false, nil
	}
	var challenged, marked bool
	sendWebhookChallenge = func(ctx context.Context, sub *db.WebhookSubscription) error {
		challenged = true
		return nil
	}
	markWebhookVerified = func(ctx context.Context, gotID uuid.UUID, userAddr string) (bool, error) {
		marked = true
		return true, nil
	}

	t.Run("missing address", func(t *testing.T) {
		if w := verifyRequest(t, h, id.String(), false); w.Code != http.StatusUnauthorized {
			t.Fatalf("got %d", w.Code)
		}
	})
	t.Run("invalid id", func(t *testing.T) {
		if w := verifyRequest(t, h, "bad", true); w.Code != http.StatusBadRequest {
			t.Fatalf("got %d", w.Code)
		}
	})
	t.Run("not the owner", func(t *testing.T) {
		stored = &db.WebhookSubscription{ID: id}
		if w := verifyRequest(t, h, "00000000-0000-0000-0000-0000000000ff", true); w.Code != http.StatusNotFound {
			t.Fatalf("got %d", w.Code)
		}
	})
	t.Run("destination answers the challenge", func(t *testing.T) {
		challenged, marked = false, false
		stored = &db.WebhookSubscription{ID: id, ChallengeToken: "tok"}
		w := verifyRequest(t, h, id.String(), true)
		if w.Code != http.StatusOK || !challenged || !marked {
			t.Fatalf("code=%d challenged=%v marked=%v body=%s", w.Code, challenged, marked, w.Body.String())
		}
		if bytes.Contains(w.Body.Bytes(), []byte("tok")) {
			t.Fatal("challenge token must never be returned to the caller")
		}
	})
	t.Run("destination fails the challenge", func(t *testing.T) {
		challenged, marked = false, false
		stored = &db.WebhookSubscription{ID: id, ChallengeToken: "tok"}
		sendWebhookChallenge = func(context.Context, *db.WebhookSubscription) error {
			return http.ErrHandlerTimeout
		}
		w := verifyRequest(t, h, id.String(), true)
		if w.Code != http.StatusUnprocessableEntity || marked {
			t.Fatalf("code=%d marked=%v", w.Code, marked)
		}
		var body map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body["verified"] != false {
			t.Fatalf("body=%v", body)
		}
	})
	t.Run("already verified is idempotent", func(t *testing.T) {
		challenged = false
		stored = &db.WebhookSubscription{ID: id, VerifiedAt: &verifiedAt}
		if w := verifyRequest(t, h, id.String(), true); w.Code != http.StatusOK || challenged {
			t.Fatalf("code=%d challenged=%v", w.Code, challenged)
		}
	})
}

func TestSendWebhookChallenge(t *testing.T) {
	origGuard := webhookChallengeURLGuard
	defer func() { webhookChallengeURLGuard = origGuard }()
	webhookChallengeURLGuard = func(string) bool { return true }

	sub := func(url string) *db.WebhookSubscription {
		return &db.WebhookSubscription{
			ID:             uuid.MustParse("00000000-0000-0000-0000-0000000000b2"),
			TargetURL:      url,
			ChallengeToken: "secret-challenge",
		}
	}
	echo := func(token string, status int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var got map[string]string
			_ = json.NewDecoder(r.Body).Decode(&got)
			if got["type"] != "webhook.verification" || got["challenge"] != "secret-challenge" {
				t.Errorf("unexpected challenge request: %v", got)
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"challenge": token})
		}))
	}

	t.Run("echoed token passes", func(t *testing.T) {
		srv := echo("secret-challenge", http.StatusOK)
		defer srv.Close()
		if err := sendWebhookChallenge(context.Background(), sub(srv.URL)); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("wrong token fails", func(t *testing.T) {
		srv := echo("other", http.StatusOK)
		defer srv.Close()
		if err := sendWebhookChallenge(context.Background(), sub(srv.URL)); err == nil {
			t.Fatal("expected an error for a wrong echo")
		}
	})
	t.Run("non-2xx fails", func(t *testing.T) {
		srv := echo("secret-challenge", http.StatusInternalServerError)
		defer srv.Close()
		if err := sendWebhookChallenge(context.Background(), sub(srv.URL)); err == nil {
			t.Fatal("expected an error for a 500")
		}
	})
	t.Run("redirects are not followed", func(t *testing.T) {
		target := echo("secret-challenge", http.StatusOK)
		defer target.Close()
		redir := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
		defer redir.Close()
		if err := sendWebhookChallenge(context.Background(), sub(redir.URL)); err == nil {
			t.Fatal("a redirect must not satisfy the challenge")
		}
	})
	t.Run("unsafe destination is refused", func(t *testing.T) {
		webhookChallengeURLGuard = func(string) bool { return false }
		defer func() { webhookChallengeURLGuard = func(string) bool { return true } }()
		if err := sendWebhookChallenge(context.Background(), sub("http://127.0.0.1:1/x")); err == nil {
			t.Fatal("expected the SSRF guard to refuse the destination")
		}
	})
}

func TestHandleCreateWebhookOrderedAndUnverified(t *testing.T) {
	h := newTestHandler(t)
	orig := createWebhookSub
	defer func() { createWebhookSub = orig }()
	var gotOrdered bool
	createWebhookSub = func(ctx context.Context, userAddr, u, secret string, eventTypes []string, ordered bool) (WebhookSubscription, error) {
		gotOrdered = ordered
		return WebhookSubscription{ID: uuid.New(), UserAddress: userAddr, URL: u, EventTypes: eventTypes, OrderedDelivery: ordered}, nil
	}
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"url":"https://example.com/hook","event_types":["invoice.created"]}`, false},
		{`{"url":"https://example.com/hook","event_types":["invoice.created"],"ordered_delivery":true}`, true},
	} {
		req := httptest.NewRequest(http.MethodPost, "/webhooks", bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(WithUserAddress(req.Context(), "GADDR..."))
		w := httptest.NewRecorder()
		h.HandleCreateWebhook(w, req)
		if w.Code != http.StatusCreated || gotOrdered != tc.want {
			t.Fatalf("code=%d ordered=%v want %v body=%s", w.Code, gotOrdered, tc.want, w.Body.String())
		}
		var out map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out["verified"] != false || out["ordered_delivery"] != tc.want {
			t.Fatalf("response=%v", out)
		}
		if _, leaked := out["challenge_token"]; leaked {
			t.Fatal("challenge token leaked")
		}
	}
}

func TestHandleTestWebhookRequiresVerifiedDestination(t *testing.T) {
	h := newTestHandler(t)
	orig := getWebhookSubByOwner
	defer func() { getWebhookSubByOwner = orig }()
	id := uuid.MustParse("00000000-0000-0000-0000-0000000000c3")
	getWebhookSubByOwner = func(context.Context, uuid.UUID, string) (*db.WebhookSubscription, bool, error) {
		return &db.WebhookSubscription{ID: id, Active: true}, true, nil
	}
	req := httptest.NewRequest(http.MethodPost, "/webhooks/"+id.String()+"/test", nil)
	req = req.WithContext(WithUserAddress(req.Context(), "GADDR..."))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleTestWebhook(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("got %d body=%s", w.Code, w.Body.String())
	}
}
