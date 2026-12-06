package metrics

import (
	"testing"
	"time"
)

func TestMetricsAggregatorStopIdempotent(t *testing.T) {
	ma := NewMetricsAggregator(nil, time.Second)
	ma.Stop()
	// Calling Stop a second time must not panic with close of closed channel.
	ma.Stop()
}
