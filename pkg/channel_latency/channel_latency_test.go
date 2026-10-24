package channellatency

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotAggregatesWindowAndDropsExpiredBuckets(t *testing.T) {
	reset()
	t.Cleanup(reset)
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	const thresholdMs = 10_000

	record(now.Add(-9*time.Minute), 7, 11_000, true, thresholdMs)
	record(now.Add(-5*time.Minute), 7, 12_500, true, thresholdMs)
	record(now.Add(-1*time.Minute), 7, 800, true, thresholdMs)
	record(now.Add(-30*time.Second), 8, 600, true, thresholdMs)
	record(now.Add(-2*time.Minute), 8, 15_000, false, thresholdMs)
	// Outside the ten-minute window: must not be counted and must be dropped.
	record(now.Add(-11*time.Minute), 9, 20_000, true, thresholdMs)
	record(now.Add(-20*time.Minute), 7, 20_000, true, thresholdMs)

	stats := Snapshot(now)
	require.Len(t, stats, 2)
	assert.Equal(t, ChannelStat{ChannelID: 7, Requests: 3, Slow: 2, AvgTtftMs: 8100, ConsecutiveSlow: 1}, stats[0])
	assert.Equal(t, ChannelStat{ChannelID: 8, Requests: 2, Slow: 1, NoFirstByte: 1, AvgTtftMs: 600, ConsecutiveSlow: 1}, stats[1])

	// The expired bucket was removed, so a narrower later window cannot see it.
	assert.Len(t, Snapshot(now.Add(2*time.Minute)), 2)
	reset()
	assert.Empty(t, Snapshot(now))
}

func TestSnapshotKeepsTheBoundaryMinuteWhenRunsDrift(t *testing.T) {
	reset()
	t.Cleanup(reset)
	// Checks run every ten minutes, so the cutoff rarely lands on a whole
	// minute. Samples from the boundary minute must still be counted; dropping
	// them would silently lose the first minute of every cycle.
	now := time.Date(2026, 10, 24, 12, 10, 5, 0, time.UTC)
	record(now.Add(-Window), 4, 800, true, 10_000)

	stats := Snapshot(now)
	require.Len(t, stats, 1)
	assert.Equal(t, 4, stats[0].ChannelID)
	assert.EqualValues(t, 1, stats[0].Requests)
}

func TestConsecutiveSlowStreakResetsOnNormalSample(t *testing.T) {
	reset()
	t.Cleanup(reset)
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	const thresholdMs = 10_000

	record(now, 3, 15_000, true, thresholdMs)
	record(now, 3, 15_000, true, thresholdMs)
	record(now, 3, 15_000, true, thresholdMs)
	stats := Snapshot(now)
	require.Len(t, stats, 1)
	assert.EqualValues(t, 3, stats[0].ConsecutiveSlow)
	assert.EqualValues(t, 3, stats[0].Slow)

	record(now, 3, 400, true, thresholdMs)
	stats = Snapshot(now)
	require.Len(t, stats, 1)
	assert.EqualValues(t, 0, stats[0].ConsecutiveSlow)
	assert.EqualValues(t, 3, stats[0].Slow, "window counters still describe every slow sample")

	// An attempt that never produced a first byte is measured by how long the
	// client waited, so a stalled channel keeps its streak instead of vanishing.
	record(now, 3, 30_000, false, thresholdMs)
	stats = Snapshot(now)
	require.Len(t, stats, 1)
	assert.EqualValues(t, 1, stats[0].NoFirstByte)
	assert.EqualValues(t, 4, stats[0].Slow)
	assert.EqualValues(t, 1, stats[0].ConsecutiveSlow)

	// A fast failure that never produced a first byte neither trips nor clears
	// the streak: only a real first byte proves the channel recovered.
	record(now, 3, 200, false, thresholdMs)
	stats = Snapshot(now)
	require.Len(t, stats, 1)
	assert.EqualValues(t, 2, stats[0].NoFirstByte)
	assert.EqualValues(t, 4, stats[0].Slow)
	assert.EqualValues(t, 1, stats[0].ConsecutiveSlow)
}

func TestSnapshotIgnoresChannelsWithoutRequests(t *testing.T) {
	reset()
	t.Cleanup(reset)
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

	record(now, 0, 15_000, true, 10_000)
	assert.Empty(t, Snapshot(now))
}
