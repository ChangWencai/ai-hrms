package idgen

import (
	"sync"
	"testing"
	"time"
)

func TestGeneratorProducesUniqueIncreasingIDs(t *testing.T) {
	generator, err := NewWithClock(3, time.Now)
	if err != nil {
		t.Fatalf("NewWithClock() error = %v", err)
	}
	seen := make(map[uint64]struct{}, 5000)
	var previous uint64
	for i := 0; i < 5000; i++ {
		id, err := generator.Next()
		if err != nil {
			t.Fatalf("Next() error = %v", err)
		}
		if id <= previous {
			t.Fatalf("ID %d is not increasing after %d", id, previous)
		}
		if _, exists := seen[id]; exists {
			t.Fatalf("duplicate ID %d", id)
		}
		seen[id] = struct{}{}
		previous = id
	}
}

func TestGeneratorIsConcurrencySafe(t *testing.T) {
	generator, err := NewWithClock(1, time.Now)
	if err != nil {
		t.Fatalf("NewWithClock() error = %v", err)
	}
	var waitGroup sync.WaitGroup
	results := make(chan uint64, 2000)
	for worker := 0; worker < 8; worker++ {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			for i := 0; i < 250; i++ {
				id, nextErr := generator.Next()
				if nextErr != nil {
					t.Errorf("Next() error = %v", nextErr)
					return
				}
				results <- id
			}
		}()
	}
	waitGroup.Wait()
	close(results)
	seen := make(map[uint64]struct{}, 2000)
	for id := range results {
		if _, exists := seen[id]; exists {
			t.Fatalf("duplicate ID %d across goroutines", id)
		}
		seen[id] = struct{}{}
	}
}

func TestGeneratorRejectsClockRegression(t *testing.T) {
	current := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	generator, err := NewWithClock(1, func() time.Time { return current })
	if err != nil {
		t.Fatalf("NewWithClock() error = %v", err)
	}
	if _, err := generator.Next(); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	current = current.Add(-time.Second)
	if _, err := generator.Next(); err == nil {
		t.Fatal("Next() accepted a clock regression")
	}
}
