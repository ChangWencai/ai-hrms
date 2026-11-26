// Package idgen provides application-assigned, globally unique 64-bit IDs.
// The generator uses a Snowflake-style layout: 41 bits of milliseconds since a
// fixed epoch, 10 bits of node ID and 12 bits of per-millisecond sequence.
package idgen

import (
	"errors"
	"sync"
	"time"
)

const (
	epochMillis  int64 = 1704067200000 // 2024-01-01T00:00:00Z
	nodeBits     uint8 = 10
	sequenceBits uint8 = 12
	maxNode      int64 = 1<<nodeBits - 1
	maxSequence  int64 = 1<<sequenceBits - 1
)

var (
	// ErrClockMovedBackwards is returned when the system clock regressed.
	ErrClockMovedBackwards = errors.New("system clock moved backwards")
	// ErrNodeIDOutOfRange is returned for an unsupported node identifier.
	ErrNodeIDOutOfRange = errors.New("node ID must be between 0 and 1023")
)

// Generator allocates unique identifiers and is safe for concurrent use.
type Generator struct {
	mu       sync.Mutex
	nodeID   int64
	lastMS   int64
	sequence int64
	now      func() time.Time
}

// New builds a generator using the system clock.
func New(nodeID uint16) (*Generator, error) {
	return NewWithClock(nodeID, time.Now)
}

// NewWithClock builds a generator with an injectable clock for tests.
func NewWithClock(nodeID uint16, now func() time.Time) (*Generator, error) {
	if int64(nodeID) > maxNode {
		return nil, ErrNodeIDOutOfRange
	}
	if now == nil {
		return nil, errors.New("clock is required")
	}
	return &Generator{nodeID: int64(nodeID), now: now}, nil
}

// Next returns the next unique identifier.
func (g *Generator) Next() (uint64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	nowMS := g.now().UnixMilli()
	if nowMS < epochMillis {
		return 0, ErrClockMovedBackwards
	}
	if nowMS < g.lastMS {
		return 0, ErrClockMovedBackwards
	}
	if nowMS == g.lastMS {
		g.sequence = (g.sequence + 1) & maxSequence
		if g.sequence == 0 {
			next, err := g.waitNextMillis(g.lastMS)
			if err != nil {
				return 0, err
			}
			nowMS = next
		}
	} else {
		g.sequence = 0
	}
	g.lastMS = nowMS

	id := (nowMS-epochMillis)<<(nodeBits+sequenceBits) | g.nodeID<<sequenceBits | g.sequence
	return uint64(id), nil
}

// waitNextMillis advances to the next millisecond. It is bounded so a frozen
// clock surfaces as an error instead of blocking the request path forever.
func (g *Generator) waitNextMillis(lastMS int64) (int64, error) {
	nowMS := g.now().UnixMilli()
	for attempt := 0; nowMS <= lastMS; attempt++ {
		if attempt >= 10 {
			return 0, ErrClockMovedBackwards
		}
		time.Sleep(time.Millisecond)
		nowMS = g.now().UnixMilli()
	}
	return nowMS, nil
}
