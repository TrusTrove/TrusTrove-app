package main

import (
	"context"
	"errors"
	"testing"
)

type fakeJobStore struct {
	progress  []int32
	completed bool
	failedMsg string
}

func (f *fakeJobStore) Progress(_ context.Context, _ int64, ledger int32) error {
	f.progress = append(f.progress, ledger)
	return nil
}
func (f *fakeJobStore) Complete(context.Context, int64) error { f.completed = true; return nil }
func (f *fakeJobStore) Fail(_ context.Context, _ int64, msg string) error {
	f.failedMsg = msg
	return nil
}

func TestRunTrackedBackfillRecordsProgressAndCompletion(t *testing.T) {
	store := &fakeJobStore{}
	var report func(int32)
	err := runTrackedBackfill(context.Background(), store, 7,
		func(fn func(int32)) { report = fn },
		func() error {
			report(101)
			report(102)
			return nil
		})
	if err != nil {
		t.Fatalf("runTrackedBackfill: %v", err)
	}
	if len(store.progress) != 2 || store.progress[1] != 102 {
		t.Errorf("progress = %v, want [101 102]", store.progress)
	}
	if !store.completed || store.failedMsg != "" {
		t.Errorf("completed=%v failed=%q; want completed only", store.completed, store.failedMsg)
	}
}

func TestRunTrackedBackfillRecordsFailure(t *testing.T) {
	store := &fakeJobStore{}
	boom := errors.New("rpc unavailable")
	err := runTrackedBackfill(context.Background(), store, 7, func(func(int32)) {}, func() error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want %v", err, boom)
	}
	if store.completed || store.failedMsg != "rpc unavailable" {
		t.Errorf("completed=%v failed=%q; want failure recorded", store.completed, store.failedMsg)
	}
}

func TestRunTrackedBackfillRecordsFailureAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &fakeJobStore{}
	err := runTrackedBackfill(ctx, store, 7, func(func(int32)) {}, func() error {
		cancel()
		return ctx.Err()
	})
	if err == nil || store.failedMsg == "" {
		t.Fatalf("err=%v failed=%q; want the cancelled run recorded as failed", err, store.failedMsg)
	}
}
