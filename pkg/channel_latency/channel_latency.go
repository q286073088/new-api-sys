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
)

// Window is the look-back period an alert check inspects. Samples are kept in
// per-minute buckets, so a sliding window costs one map pass and never needs a
// background compaction loop.
const Window = 10 * time.Minute

// CheckInterval is how often the scheduled check aggregates the window. It
// matches Window so consecutive runs cover the timeline without re-reporting
// the same minutes, and sampling only has to hold ~ten buckets at a time.
const CheckInterval = 10 * time.Minute

const bucketSeconds int64 = 60

// maxStreak bounds the consecutive counter so a channel that is slow only now
// and then cannot accumulate an unbounded value.
const maxStreak int64 = 1000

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

// samplingConfig is published by the alert check and read on the relay path. It
// is immutable and replaced atomically, so sampling never reads the mutable
// settings struct held by the host. Nil means sampling is disabled.
type samplingConfig struct {
	thresholdMs int64
}

var (
	buckets sync.Map // bucket start unix second -> *minuteBucket
	streaks sync.Map // channel id -> *atomic.Int64
	active  atomic.Pointer[samplingConfig]
)

// Configure publishes the sampling configuration. Only the node that runs the
// alert check calls it, so the relay path of every other node stays at one nil
// atomic load. Disabling sampling also drops the collected window.
func Configure(enabled bool, thresholdSeconds int) {
	if !enabled {
		if active.Swap(nil) != nil {
			reset()
		}
		return
	}
	thresholdMs := int64(thresholdSeconds) * 1000
	if current := active.Load(); current != nil && current.thresholdMs == thresholdMs {
		return
	}
	active.Store(&samplingConfig{thresholdMs: thresholdMs})
}

// RecordAttempt samples one upstream attempt of a relay request. Callers invoke
// it once per attempt, after the attempt finished and before the next retry, so
// latency is attributed to the channel that actually served it. Attempts that
// start after a first byte was already sent (mid-stream retries) must not be
// passed here: their latency was measured on the earlier attempt.
func RecordAttempt(ctx context.Context, channelID int, startedAt time.Time, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) {
	cfg := active.Load()
	if cfg == nil || info == nil || !info.IsStream || info.IsChannelTest || channelID <= 0 {
		return
	}
	// Business rejections, client cancellations and content filters are not
	// channel samples.
	if perfmetrics.ClassifyRelayOutcome(ctx, info, apiErr) == perfmetrics.OutcomeIgnored {
		return
	}
	now := time.Now()
	hasFirstByte := info.FirstResponseTime.After(startedAt)
	// Without a first byte the wait until the attempt ended is what the client
	// experienced, so a channel that stalls and then fails upstream still shows
	// up as a slow first byte instead of vanishing from the window.
	latencyMs := now.Sub(startedAt).Milliseconds()
	if hasFirstByte {
		latencyMs = info.FirstResponseTime.Sub(startedAt).Milliseconds()
	}
	record(now, channelID, latencyMs, hasFirstByte, cfg.thresholdMs)
}

// record adds one streamed-request sample to the minute bucket containing now.
// latencyMs is the first-byte wait, or the whole attempt when no first byte ever
// arrived. A sample is slow when it exceeds thresholdMs; only a real first byte
// within the threshold proves the channel is healthy again, so a fast rejection
// that never produced a byte neither trips nor resets the streak.
func record(now time.Time, channelID int, latencyMs int64, hasFirstByte bool, thresholdMs int64) {
	if channelID <= 0 {
		return
	}
	counters := bucketCounters(now.Unix()-now.Unix()%bucketSeconds, channelID)
	counters.requests.Add(1)
	if latencyMs < 0 {
		latencyMs = 0
	}
	if hasFirstByte {
		counters.ttftSumMs.Add(latencyMs)
		counters.ttftCount.Add(1)
	} else {
		counters.noFirstByte.Add(1)
	}
	streak := channelStreak(channelID)
	if latencyMs > thresholdMs {
		counters.slow.Add(1)
		addStreak(streak)
		return
	}
	if hasFirstByte {
		streak.Store(0)
	}
}

func addStreak(streak *atomic.Int64) {
	if streak.Add(1) > maxStreak {
		streak.Store(maxStreak)
	}
}

func bucketCounters(bucketTs int64, channelID int) *channelCounters {
	value, ok := buckets.Load(bucketTs)
	if !ok {
		value, _ = buckets.LoadOrStore(bucketTs, &minuteBucket{})
	}
	bucket := value.(*minuteBucket)
	raw, ok := bucket.channels.Load(channelID)
	if !ok {
		raw, _ = bucket.channels.LoadOrStore(channelID, &channelCounters{})
	}
	return raw.(*channelCounters)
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
// Buckets are whole minutes, so the cutoff snaps to the start of the minute that
// contains it. Rounding up would drop that boundary minute, which matters now
// that runs are ten minutes apart: the first minute of every cycle would be
// lost. The counted range is therefore Window rounded out to whole minutes.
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

func reset() {
	buckets.Range(func(key, _ any) bool {
		buckets.Delete(key)
		return true
	})
	streaks.Range(func(key, _ any) bool {
		streaks.Delete(key)
		return true
	})
}
