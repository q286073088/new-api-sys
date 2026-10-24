package channellatency

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// Window is the look-back period an alert check inspects. Samples are kept in
// per-minute buckets, so a sliding window costs one map pass and never needs a
// background compaction loop.
const Window = 10 * time.Minute

const bucketSeconds int64 = 60

// ChannelStat is one channel's streamed-request summary for the window.
type ChannelStat struct {
	ChannelID   int   `json:"channel_id"`
	Requests    int64 `json:"requests"`
	Slow        int64 `json:"slow"`
	NoFirstByte int64 `json:"no_first_byte"`
	AvgTtftMs   int64 `json:"avg_ttft_ms"`
	// ConsecutiveSlow is the current streak of slow first-byte samples. A
	// normal sample resets it, and it is dropped together with the channel's
	// window state once the channel stops serving requests.
	ConsecutiveSlow int64 `json:"consecutive_slow"`
}

type channelCounters struct {
	requests    atomic.Int64
	slow        atomic.Int64
	noFirstByte atomic.Int64
	ttftSumMs   atomic.Int64
	ttftCount   atomic.Int64
}

type minuteBucket struct {
	channels sync.Map // channel id -> *channelCounters
}

var (
	buckets sync.Map // bucket start unix second -> *minuteBucket
	streaks sync.Map // channel id -> *atomic.Int64
)

// RecordRelay samples one finished relay exactly once, at its request boundary.
// Only streamed requests bound to a real channel count, and business rejections
// or client cancellations are skipped so they cannot raise false alerts.
func RecordRelay(ctx context.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) {
	if info == nil || !operation_setting.GetMonitorSetting().ChannelLatencyAlertEnabled {
		return
	}
	if info.IsChannelTest || !info.IsStream || info.GetChannelID() <= 0 {
		return
	}
	if perfmetrics.ClassifyRelayOutcome(ctx, info, apiErr) == perfmetrics.OutcomeIgnored {
		return
	}
	thresholdMs := int64(operation_setting.GetMonitorSetting().ChannelLatencyThresholdSeconds) * 1000
	hasFirstByte := info.HasSendResponse()
	ttftMs := int64(0)
	if hasFirstByte {
		ttftMs = info.FirstResponseTime.Sub(info.StartTime).Milliseconds()
	}
	Record(time.Now(), info.GetChannelID(), ttftMs, hasFirstByte, apiErr == nil, thresholdMs)
}

// Record adds one streamed-request sample to the minute bucket containing now.
// A sample is slow when its first byte took longer than thresholdMs, or when a
// stream ended without a first byte and without an upstream error.
func Record(now time.Time, channelID int, ttftMs int64, hasFirstByte, completed bool, thresholdMs int64) {
	if channelID <= 0 {
		return
	}
	bucketTs := now.Unix() - now.Unix()%bucketSeconds
	value, _ := buckets.LoadOrStore(bucketTs, &minuteBucket{})
	raw, _ := value.(*minuteBucket).channels.LoadOrStore(channelID, &channelCounters{})
	counters := raw.(*channelCounters)
	counters.requests.Add(1)

	streak := channelStreak(channelID)
	if !hasFirstByte {
		counters.noFirstByte.Add(1)
		if completed {
			counters.slow.Add(1)
			streak.Add(1)
		}
		return
	}
	if ttftMs < 0 {
		ttftMs = 0
	}
	counters.ttftSumMs.Add(ttftMs)
	counters.ttftCount.Add(1)
	if ttftMs > thresholdMs {
		counters.slow.Add(1)
		streak.Add(1)
		return
	}
	streak.Store(0)
}

func channelStreak(channelID int) *atomic.Int64 {
	if value, ok := streaks.Load(channelID); ok {
		return value.(*atomic.Int64)
	}
	value, _ := streaks.LoadOrStore(channelID, &atomic.Int64{})
	return value.(*atomic.Int64)
}

// Snapshot aggregates every bucket inside Window and drops the expired ones, so
// memory stays proportional to the channels seen in the last ten minutes.
func Snapshot(now time.Time) []ChannelStat {
	cutoff := now.Add(-Window).Unix()
	oldest := cutoff - cutoff%bucketSeconds
	merged := map[int]*ChannelStat{}
	ttftSums := map[int]int64{}
	ttftCounts := map[int]int64{}
	buckets.Range(func(key, value any) bool {
		bucketTs := key.(int64)
		if bucketTs < oldest {
			buckets.Delete(key)
			return true
		}
		value.(*minuteBucket).channels.Range(func(channelKey, channelValue any) bool {
			channelID := channelKey.(int)
			counters := channelValue.(*channelCounters)
			stat, ok := merged[channelID]
			if !ok {
				stat = &ChannelStat{ChannelID: channelID}
				merged[channelID] = stat
			}
			stat.Requests += counters.requests.Load()
			stat.Slow += counters.slow.Load()
			stat.NoFirstByte += counters.noFirstByte.Load()
			ttftSums[channelID] += counters.ttftSumMs.Load()
			ttftCounts[channelID] += counters.ttftCount.Load()
			return true
		})
		return true
	})

	stats := make([]ChannelStat, 0, len(merged))
	for channelID, stat := range merged {
		if stat.Requests <= 0 {
			streaks.Delete(channelID)
			continue
		}
		if count := ttftCounts[channelID]; count > 0 {
			stat.AvgTtftMs = ttftSums[channelID] / count
		}
		if streak, ok := streaks.Load(channelID); ok {
			stat.ConsecutiveSlow = streak.(*atomic.Int64).Load()
		}
		stats = append(stats, *stat)
	}
	streaks.Range(func(key, _ any) bool {
		if _, ok := merged[key.(int)]; !ok {
			streaks.Delete(key)
		}
		return true
	})
	sort.Slice(stats, func(i, j int) bool { return stats[i].ChannelID < stats[j].ChannelID })
	return stats
}

// Reset drops all samples. Tests use it to isolate cases.
func Reset() {
	buckets.Range(func(key, _ any) bool {
		buckets.Delete(key)
		return true
	})
	streaks.Range(func(key, _ any) bool {
		streaks.Delete(key)
		return true
	})
}
