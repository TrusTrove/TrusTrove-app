package api

import (
	"context"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"trusttrove/indexer/db"
)

// ReadinessConfig defines the configuration for the indexer readiness lag gate.
type ReadinessConfig struct {
	MaxLedgerLag         uint32
	SustainedDuration    time.Duration
	CheckInterval        time.Duration
	GetChainLatestLedger func(context.Context) (uint32, error)
}

// DefaultReadinessConfig returns production-ready defaults for the readiness gate.
func DefaultReadinessConfig() ReadinessConfig {
	return ReadinessConfig{
		MaxLedgerLag:      100,
		SustainedDuration: 30 * time.Second,
		CheckInterval:     5 * time.Second,
	}
}

// ReadinessGate tracks indexer lag and evaluates whether the service is ready to serve traffic.
type ReadinessGate struct {
	cfg           ReadinessConfig
	mu            sync.Mutex
	lastHealthy   time.Time
	laggingSince  *time.Time
	currentLag    uint32
	latestIndexed uint32
	latestChain   uint32
	stopChan      chan struct{}
	doneChan      chan struct{}
}

// NewReadinessGate creates and initializes a ReadinessGate.
func NewReadinessGate(cfg ReadinessConfig) *ReadinessGate {
	if cfg.MaxLedgerLag == 0 {
		cfg.MaxLedgerLag = 100
	}
	if cfg.SustainedDuration == 0 {
		cfg.SustainedDuration = 30 * time.Second
	}
	if cfg.CheckInterval == 0 {
		cfg.CheckInterval = 5 * time.Second
	}
	now := time.Now()
	return &ReadinessGate{
		cfg:         cfg,
		lastHealthy: now,
		stopChan:    make(chan struct{}),
		doneChan:    make(chan struct{}),
	}
}

// Start begins the background check loop for the readiness gate.
func (g *ReadinessGate) Start() {
	if g.cfg.GetChainLatestLedger == nil {
		close(g.doneChan)
		return
	}
	go func() {
		defer close(g.doneChan)
		ticker := time.NewTicker(g.cfg.CheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-g.stopChan:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				g.evaluate(ctx)
				cancel()
			}
		}
	}()
}

// Stop shuts down the readiness gate background loop.
func (g *ReadinessGate) Stop() {
	close(g.stopChan)
	<-g.doneChan
}

func (g *ReadinessGate) evaluate(ctx context.Context) {
	indexed, err := db.GetLatestProcessedLedger(ctx)
	if err != nil {
		return
	}
	chain, err := g.cfg.GetChainLatestLedger(ctx)
	if err != nil {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.latestIndexed = uint32(indexed)
	g.latestChain = chain

	var lag uint32
	if chain > uint32(indexed) {
		lag = chain - uint32(indexed)
	}
	g.currentLag = lag

	now := time.Now()
	if lag <= g.cfg.MaxLedgerLag {
		g.lastHealthy = now
		g.laggingSince = nil
	} else {
		if g.laggingSince == nil {
			s := now
			g.laggingSince = &s
		}
	}
}

// IsReady returns true if the indexer is either within the allowed lag or has not breached for longer than SustainedDuration.
func (g *ReadinessGate) IsReady() (bool, uint32, uint32, uint32) {
	g.mu.Lock()
	defer g.mu.Unlock()

	lag := g.currentLag
	if lag <= g.cfg.MaxLedgerLag {
		return true, lag, g.latestIndexed, g.latestChain
	}

	if g.laggingSince == nil {
		return true, lag, g.latestIndexed, g.latestChain
	}

	if time.Since(*g.laggingSince) < g.cfg.SustainedDuration {
		return true, lag, g.latestIndexed, g.latestChain
	}

	return false, lag, g.latestIndexed, g.latestChain
}
