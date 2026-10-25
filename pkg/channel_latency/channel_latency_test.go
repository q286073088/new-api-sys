package channellatency

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotAggregatesWindowAndDropsExpiredBuckets(t *testing.T) {
	state := &samplingState{thresholdMs: 10_000}
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

	state.record(now.Add(-9*time.Minute), 7, 11_000, true)
	state.record(now.Add(-5*time.Minute), 7, 12_500, true)
	state.record(now.Add(-1*time.Minute), 7, 800, true)
	state.record(now.Add(-30*time.Second), 8, 600, true)
	state.record(now.Add(-2*time.Minute), 8, 15_000, false)
	// Outside the ten-minute window: must not be counted and must be dropped.
	state.record(now.Add(-11*time.Minute), 9, 20_000, true)
	state.record(now.Add(-20*time.Minute), 7, 20_000, true)

	stats := state.snapshot(now).Channels
	require.Len(t, stats, 2)
	assert.Equal(t, ChannelStat{ChannelID: 7, Requests: 3, Slow: 2, AvgTtftMs: 8100, ConsecutiveSlow: 1}, stats[0])
	assert.Equal(t, ChannelStat{ChannelID: 8, Requests: 2, Slow: 1, NoFirstByte: 1, AvgTtftMs: 600, ConsecutiveSlow: 1}, stats[1])

	assert.Len(t, state.snapshot(now.Add(2*time.Minute)).Channels, 2)
	assert.Empty(t, state.snapshot(now.Add(11*time.Minute)).Channels, "inactive channels leave the window")
}

func TestSnapshotKeepsTheBoundaryMinuteWhenRunsDrift(t *testing.T) {
	state := &samplingState{thresholdMs: 10_000}
	// Checks run every ten minutes, so the cutoff rarely lands on a whole
	// minute. Samples from the boundary minute must still be counted; dropping
	// them would silently lose the first minute of every cycle.
	now := time.Date(2026, 10, 24, 12, 10, 5, 0, time.UTC)
	state.record(now.Add(-Window), 4, 800, true)

	stats := state.snapshot(now).Channels
	require.Len(t, stats, 1)
	assert.Equal(t, 4, stats[0].ChannelID)
	assert.EqualValues(t, 1, stats[0].Requests)
}

func TestConsecutiveSlowStreakResetsOnNormalSample(t *testing.T) {
	state := &samplingState{thresholdMs: 10_000}
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

	state.record(now, 3, 15_000, true)
	state.record(now, 3, 15_000, true)
	state.record(now, 3, 15_000, true)
	stats := state.snapshot(now).Channels
	require.Len(t, stats, 1)
	assert.EqualValues(t, 3, stats[0].ConsecutiveSlow)
	assert.EqualValues(t, 3, stats[0].Slow)

	state.record(now, 3, 400, true)
	stats = state.snapshot(now).Channels
	require.Len(t, stats, 1)
	assert.EqualValues(t, 0, stats[0].ConsecutiveSlow)
	assert.EqualValues(t, 3, stats[0].Slow, "window counters still describe every slow sample")

	// An attempt that never produced a first byte is measured by how long the
	// client waited, so a stalled channel keeps its streak instead of vanishing.
	state.record(now, 3, 30_000, false)
	stats = state.snapshot(now).Channels
	require.Len(t, stats, 1)
	assert.EqualValues(t, 1, stats[0].NoFirstByte)
	assert.EqualValues(t, 4, stats[0].Slow)
	assert.EqualValues(t, 1, stats[0].ConsecutiveSlow)

	// A fast failure that never produced a first byte neither trips nor clears
	// the streak: only a real first byte proves the channel recovered.
	state.record(now, 3, 200, false)
	stats = state.snapshot(now).Channels
	require.Len(t, stats, 1)
	assert.EqualValues(t, 2, stats[0].NoFirstByte)
	assert.EqualValues(t, 4, stats[0].Slow)
	assert.EqualValues(t, 1, stats[0].ConsecutiveSlow)
}

func TestSnapshotIgnoresChannelsWithoutRequests(t *testing.T) {
	state := &samplingState{thresholdMs: 10_000}
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

	state.record(now, 0, 15_000, true)
	assert.Empty(t, state.snapshot(now).Channels)
}

func TestSnapshotCoversSamplesBetweenDelayedChecks(t *testing.T) {
	previous := time.Date(2026, 10, 24, 12, 0, 50, 0, time.UTC)
	for _, firstCheck := range []bool{false, true} {
		name := "after previous check"
		if firstCheck {
			name = "after enabling sampling"
		}
		t.Run(name, func(t *testing.T) {
			state := &samplingState{thresholdMs: 10_000, lastSnapshot: previous}
			if !firstCheck {
				assert.Empty(t, state.snapshot(previous).Channels)
			}
			// Notification delivery and scheduling delay the next check by 32s.
			// This sample would be lost by a fixed ten-minute look-back.
			state.record(previous.Add(5*time.Second), 4, 15_000, true)
			now := previous.Add(Window + 32*time.Second)
			snapshot := state.snapshot(now)
			assert.Equal(t, previous, snapshot.StartedAt)
			assert.Equal(t, now, snapshot.EndedAt)
			assert.Equal(t, 10, snapshot.ThresholdSeconds)
			require.Len(t, snapshot.Channels, 1)
			assert.Equal(t, ChannelStat{ChannelID: 4, Requests: 1, Slow: 1, AvgTtftMs: 15_000, ConsecutiveSlow: 1}, snapshot.Channels[0])

			// The next normal run removes the old sample and its streak.
			assert.Empty(t, state.snapshot(now.Add(Window)).Channels)
			state.record(now.Add(Window+time.Second), 4, 15_000, true)
			snapshot = state.snapshot(now.Add(Window + time.Second))
			require.Len(t, snapshot.Channels, 1)
			assert.EqualValues(t, 1, snapshot.Channels[0].ConsecutiveSlow)
		})
	}
}
