package ipc

import (
	"testing"
	"time"
)

func TestDurationMillisecondsPreservesSubMillisecondPrecision(t *testing.T) {
	got := DurationMilliseconds(1750 * time.Microsecond)
	if got != 1.75 {
		t.Fatalf("expected 1.75 ms, got %v", got)
	}
}
