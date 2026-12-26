package db

import (
	"context"
	"testing"
)

// The tests below cover #1267 (opt-in ordered delivery) and #1268 (only
// verified destinations receive deliveries) at the claim query.

func TestOrderedSubscriptionClaimsOneDeliveryAtATime(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()

	ordered := newClaimTestSubscription(t, ctx, "ord-a")
	if _, err := Pool.Exec(ctx, "UPDATE webhook_subscriptions SET ordered_delivery = TRUE WHERE id = $1", ordered.ID); err != nil {
		t.Fatalf("enable ordered delivery: %v", err)
	}
	other := newClaimTestSubscription(t, ctx, "ord-b")
	orderedIDs := queueClaimTestDeliveries(t, ctx, ordered, "ord-a", 3)
	otherIDs := queueClaimTestDeliveries(t, ctx, other, "ord-b", 3)

	// First claim: only the oldest ordered delivery, but every unordered one.
	claimed, err := GetPendingDeliveries(ctx, 50)
	if err != nil {
		t.Fatalf("GetPendingDeliveries: %v", err)
	}
	mine := filterMine(claimed, ordered.ID)
	if len(mine) != 1 || mine[0].ID != orderedIDs[0] {
		t.Fatalf("ordered subscription claimed %v, want only %d", deliveryIDs(mine), orderedIDs[0])
	}
	if got := filterMine(claimed, other.ID); len(got) != len(otherIDs) {
		t.Fatalf("an ordered subscription must not block others: claimed %v of %v", deliveryIDs(got), otherIDs)
	}

	// While the first is still pending (in flight or waiting to retry), the
	// rest stay blocked: retries cannot be overtaken.
	if again, _ := GetPendingDeliveries(ctx, 50); len(filterMine(again, ordered.ID)) != 0 {
		t.Fatalf("later deliveries overtook a pending one")
	}

	// Once the first is delivered the next one is released, still alone.
	if err := MarkDeliverySuccess(ctx, orderedIDs[0], 200, "ok"); err != nil {
		t.Fatalf("MarkDeliverySuccess: %v", err)
	}
	next, err := GetPendingDeliveries(ctx, 50)
	if err != nil {
		t.Fatalf("GetPendingDeliveries: %v", err)
	}
	mine = filterMine(next, ordered.ID)
	if len(mine) != 1 || mine[0].ID != orderedIDs[1] {
		t.Fatalf("after delivery claimed %v, want only %d", deliveryIDs(mine), orderedIDs[1])
	}
}

func TestUnverifiedSubscriptionReceivesNoDeliveries(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()

	sub := newClaimTestSubscription(t, ctx, "unverified")
	queued := queueClaimTestDeliveries(t, ctx, sub, "unverified", 2)
	if _, err := Pool.Exec(ctx, "UPDATE webhook_subscriptions SET verified_at = NULL WHERE id = $1", sub.ID); err != nil {
		t.Fatalf("clear verified_at: %v", err)
	}

	claimed, err := GetPendingDeliveries(ctx, 50)
	if err != nil {
		t.Fatalf("GetPendingDeliveries: %v", err)
	}
	if got := filterMine(claimed, sub.ID); len(got) != 0 {
		t.Fatalf("unverified destination was handed %v", deliveryIDs(got))
	}

	subs, err := ListActiveWebhookSubscriptionsForEvent(ctx, sub.EventTypes[0])
	if err != nil {
		t.Fatalf("ListActiveWebhookSubscriptionsForEvent: %v", err)
	}
	for _, s := range subs {
		if s.ID == sub.ID {
			t.Fatal("unverified destination is still fanned out to")
		}
	}

	if _, err := Pool.Exec(ctx, "UPDATE webhook_subscriptions SET verified_at = CURRENT_TIMESTAMP, user_address = 'GOWNER' WHERE id = $1", sub.ID); err != nil {
		t.Fatalf("set verified: %v", err)
	}
	claimed, err = GetPendingDeliveries(ctx, 50)
	if err != nil {
		t.Fatalf("GetPendingDeliveries: %v", err)
	}
	if got := filterMine(claimed, sub.ID); len(got) != len(queued) {
		t.Fatalf("verified destination claimed %d of %d", len(got), len(queued))
	}
}

func TestMarkWebhookSubscriptionVerifiedChecksOwner(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()

	sub := newClaimTestSubscription(t, ctx, "owner")
	if _, err := Pool.Exec(ctx, "UPDATE webhook_subscriptions SET verified_at = NULL, user_address = 'GOWNER' WHERE id = $1", sub.ID); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if ok, err := MarkWebhookSubscriptionVerified(ctx, sub.ID, "GSOMEONEELSE"); err != nil || ok {
		t.Fatalf("other user verified the subscription: ok=%v err=%v", ok, err)
	}
	if ok, err := MarkWebhookSubscriptionVerified(ctx, sub.ID, "GOWNER"); err != nil || !ok {
		t.Fatalf("owner could not verify: ok=%v err=%v", ok, err)
	}
	got, err := GetWebhookSubscriptionByID(ctx, sub.ID)
	if err != nil || got == nil || got.VerifiedAt == nil || got.ChallengeToken == "" {
		t.Fatalf("subscription after verify: %+v err=%v", got, err)
	}
}
