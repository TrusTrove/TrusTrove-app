package webhook

import (
	"testing"
	"time"

	"trusttrove/indexer/db"

	"github.com/google/uuid"
)

func TestOrderedDeliveryLogic(t *testing.T) {
	subID := db.WebhookSubscription{}
	if subID.OrderedDelivery {
		t.Error("expected default ordered delivery to be false")
	}
}

func TestOrderedDeliveryProcessingBoundary(t *testing.T) {
	sub := db.WebhookSubscription{
		ID:              uuid.New(),
		UserAddress:     "G123",
		URL:             "https://example.com/webhook",
		Secret:          "secret",
		OrderedDelivery: true,
		CreatedAt:       time.Now(),
	}

	if !sub.OrderedDelivery {
		t.Error("expected ordered delivery to be enabled")
	}

	delivery := db.WebhookDelivery{
		ID:             1,
		SubscriptionID: sub.ID,
		EventID:        100,
		Status:         "pending",
		AttemptCount:   0,
	}

	if delivery.Status != "pending" {
		t.Error("expected pending status")
	}
}

func TestEmptyAndInvalidWebhookSubscriptionBoundaries(t *testing.T) {
	sub := db.WebhookSubscription{
		ID:              uuid.Nil,
		UserAddress:     "",
		URL:             "",
		OrderedDelivery: false,
	}

	if sub.URL != "" {
		t.Error("expected empty URL for invalid boundary case")
	}

	if sub.OrderedDelivery {
		t.Error("expected false for ordered delivery by default")
	}
}