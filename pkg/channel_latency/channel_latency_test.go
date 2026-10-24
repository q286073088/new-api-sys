package channellatency

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotAggregatesWindowAndDropsExpiredBuckets(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	const thresholdMs = 10_000

	Record(now.Add(-9*time.Minute), 7, 11_000, true, true, thresholdMs)
	Record(now.Add(-5*time.Minute), 7, 12_500, true, true, thresholdMs)
	Record(now.Add(-1*time.Minute), 7, 800, true, true, thresholdMs)
	Record(now.Add(-30*time.Second), 8, 600, true, true, thresholdMs)
	Record(now.Add(-2*time.Minute), 8, 0, false, true, thresholdMs)
	// Outside the ten-minute window: must not be counted and must be dropped.
	Record(now.Add(-11*time.Minute), 9, 20_000, true, true, thresholdMs)
	Record(now.Add(-20*time.Minute), 7, 20_000, true, true, thresholdMs)

	stats := Snapshot(now)
	require.Len(t, stats, 2)
	assert.Equal(t, ChannelStat{ChannelID: 7, Requests: 3, Slow: 2, AvgTtftMs: 8100, ConsecutiveSlow: 1}, stats[0])
	assert.Equal(t, ChannelStat{ChannelID: 8, Requests: 2, Slow: 1, NoFirstByte: 1, AvgTtftMs: 600, ConsecutiveSlow: 1}, stats[1])

	// The expired bucket was removed, so a narrower later window cannot see it.
	assert.Len(t, Snapshot(now.Add(2*time.Minute)), 2)
	Reset()
	assert.Empty(t, Snapshot(now))
}

func TestConsecutiveSlowStreakResetsOnNormalSample(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	const thresholdMs = 10_000

	Record(now, 3, 15_000, true, true, thresholdMs)
	Record(now, 3, 15_000, true, true, thresholdMs)
	Record(now, 3, 15_000, true, true, thresholdMs)
	stats := Snapshot(now)
	require.Len(t, stats, 1)
	assert.EqualValues(t, 3, stats[0].ConsecutiveSlow)
	assert.EqualValues(t, 3, stats[0].Slow)

	Record(now, 3, 400, true, true, thresholdMs)
	stats = Snapshot(now)
	require.Len(t, stats, 1)
	assert.EqualValues(t, 0, stats[0].ConsecutiveSlow)
	assert.EqualValues(t, 3, stats[0].Slow, "window counters still describe every slow sample")

	// A request that ends before any first byte counts as slow only when it
	// completed; an upstream error is not the channel's first-byte fault.
	Record(now, 3, 0, false, false, thresholdMs)
	stats = Snapshot(now)
	require.Len(t, stats, 1)
	assert.EqualValues(t, 1, stats[0].NoFirstByte)
	assert.EqualValues(t, 3, stats[0].Slow)
	assert.EqualValues(t, 0, stats[0].ConsecutiveSlow)

	Record(now, 3, 0, false, true, thresholdMs)
	stats = Snapshot(now)
	require.Len(t, stats, 1)
	assert.EqualValues(t, 1, stats[0].ConsecutiveSlow)
}

func TestSnapshotIgnoresChannelsWithoutRequests(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

	Record(now, 0, 15_000, true, true, 10_000)
	assert.Empty(t, Snapshot(now))
}
