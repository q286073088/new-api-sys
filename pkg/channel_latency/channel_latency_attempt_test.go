package channellatency

import (
	"context"
	"testing"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func streamAttempt(now time.Time, channelID int, ttft time.Duration) (*relaycommon.RelayInfo, time.Time) {
	startedAt := now
	info := &relaycommon.RelayInfo{IsStream: true, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID}}
	if ttft >= 0 {
		info.FirstResponseTime = startedAt.Add(ttft)
	}
	return info, startedAt
}

func TestRecordAttemptSkipsSamplesThatAreNotChannelLatency(t *testing.T) {
	Configure(false, 0)
	t.Cleanup(func() { Configure(false, 0) })
	Configure(true, 10)
	now := time.Now()

	// Sampling stays off until Configure publishes a threshold.
	Configure(false, 0)
	info, startedAt := streamAttempt(now, 5, 15*time.Second)
	RecordAttempt(context.Background(), 5, startedAt, info, nil)
	assert.Empty(t, Snapshot(now).Channels)

	Configure(true, 10)
	info, startedAt = streamAttempt(now, 5, 15*time.Second)
	RecordAttempt(context.Background(), 5, startedAt, info, nil)
	require.Len(t, Snapshot(now).Channels, 1, "a streamed attempt with a real channel is sampled")

	nonStream, nonStreamStart := streamAttempt(now, 6, 15*time.Second)
	nonStream.IsStream = false
	RecordAttempt(context.Background(), 6, nonStreamStart, nonStream, nil)

	channelTest, channelTestStart := streamAttempt(now, 7, 15*time.Second)
	channelTest.IsChannelTest = true
	RecordAttempt(context.Background(), 7, channelTestStart, channelTest, nil)

	noChannel, noChannelStart := streamAttempt(now, 0, 15*time.Second)
	RecordAttempt(context.Background(), 0, noChannelStart, noChannel, nil)

	cancelled, cancelledStart := streamAttempt(now, 8, 15*time.Second)
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	RecordAttempt(cancelCtx, 8, cancelledStart, cancelled, nil)

	for _, channelID := range []int{6, 7, 8} {
		assert.NotContains(t, statChannelIDs(Snapshot(now).Channels), channelID, "channel %d must not be sampled", channelID)
	}
}

func TestRecordAttemptAttributesEachAttemptToItsOwnChannel(t *testing.T) {
	Configure(false, 0)
	t.Cleanup(func() { Configure(false, 0) })
	Configure(true, 10)
	now := time.Now()

	// Channel 1 stalls for 20s and fails over to channel 2, which answers fast.
	slow, slowStart := streamAttempt(now, 1, 20*time.Second)
	RecordAttempt(context.Background(), 1, slowStart, slow, nil)
	fast, fastStart := streamAttempt(now, 2, 300*time.Millisecond)
	RecordAttempt(context.Background(), 2, fastStart, fast, nil)

	stats := Snapshot(now).Channels
	require.Len(t, stats, 2)
	assert.Equal(t, ChannelStat{ChannelID: 1, Requests: 1, Slow: 1, AvgTtftMs: 20000, ConsecutiveSlow: 1}, stats[0])
	assert.Equal(t, ChannelStat{ChannelID: 2, Requests: 1, AvgTtftMs: 300}, stats[1])
}

func TestConfigureDisablingSamplingDropsCollectedWindow(t *testing.T) {
	Configure(false, 0)
	t.Cleanup(func() { Configure(false, 0) })
	Configure(true, 10)
	now := time.Now()
	info, startedAt := streamAttempt(now, 9, 15*time.Second)
	RecordAttempt(context.Background(), 9, startedAt, info, nil)
	require.Len(t, Snapshot(now).Channels, 1)

	Configure(false, 0)
	assert.Empty(t, Snapshot(now).Channels, "a disabled feature keeps no samples")
	Configure(true, 10)
	assert.Empty(t, Snapshot(now).Channels, "re-enabling starts with a fresh window")
}

func statChannelIDs(stats []ChannelStat) []int {
	ids := make([]int, 0, len(stats))
	for _, stat := range stats {
		ids = append(ids, stat.ChannelID)
	}
	return ids
}

func TestConfigureThresholdChangeStartsFreshSampling(t *testing.T) {
	Configure(false, 0)
	t.Cleanup(func() { Configure(false, 0) })
	Configure(true, 10)
	now := time.Now()
	oldState := active.Load()
	for range 3 {
		oldState.record(now, 9, 15_000, true)
	}
	Configure(true, 10)
	stats := Snapshot(now).Channels
	require.Len(t, stats, 1)
	assert.EqualValues(t, 3, stats[0].ConsecutiveSlow, "unchanged settings preserve the window")

	Configure(true, 60)
	assert.Empty(t, Snapshot(now).Channels, "a new threshold drops counters classified by the old threshold")
	// A relay attempt already recording in the previous state may finish late.
	oldState.record(now, 9, 65_000, true)
	assert.Empty(t, Snapshot(now).Channels, "late records from the old state cannot contaminate the new window")

	info, startedAt := streamAttempt(now, 9, 15*time.Second)
	RecordAttempt(context.Background(), 9, startedAt, info, nil)
	snapshot := Snapshot(now)
	assert.Equal(t, 60, snapshot.ThresholdSeconds)
	require.Len(t, snapshot.Channels, 1)
	assert.Equal(t, ChannelStat{ChannelID: 9, Requests: 1, AvgTtftMs: 15_000}, snapshot.Channels[0])
}
