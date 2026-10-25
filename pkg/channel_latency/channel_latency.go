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

// Window is the minimum look-back period an alert check inspects. A delayed
// check extends it back to the previous snapshot so intervening samples survive.
// Per-minute buckets need no background compaction loop.
const Window = 10 * time.Minute

// CheckInterval is how often the scheduled check aggregates the window. It
// matches Window in normal operation; snapshots also cover notification and
// scheduling delays between runs.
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

// WindowSnapshot keeps the sampling threshold and covered interval with their
// channel statistics, including any extra time since a delayed previous check.
type WindowSnapshot struct {
	Channels         []ChannelStat
	StartedAt        time.Time
	EndedAt          time.Time
	ThresholdSeconds int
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

// samplingState owns one immutable threshold and its samples. Publishing a new
// state isolates in-flight records from an earlier threshold or enabled period.
// Nil means sampling is disabled.
type samplingState struct {
	thresholdMs int64
	buckets     sync.Map // bucket start unix second -> *minuteBucket
	streaks     sync.Map // channel id -> *atomic.Int64

	snapshotMu   sync.Mutex
	lastSnapshot time.Time
}

var active atomic.Pointer[samplingState]

// Configure publishes the sampling configuration. Only the node that runs the
// alert check calls it, so the relay path of every other node stays at one nil
// atomic load. Disabling sampling also drops the collected window.
func Configure(enabled bool, thresholdSeconds int) {
	if !enabled {
		active.Store(nil)
		return
	}
	thresholdMs := int64(thresholdSeconds) * 1000
	if current := active.Load(); current != nil && current.thresholdMs == thresholdMs {
		return
	}
	active.Store(&samplingState{thresholdMs: thresholdMs, lastSnapshot: time.Now()})
}

// RecordAttempt samples one upstream attempt of a relay request. Callers invoke
// it once per attempt, after the attempt finished and before the next retry, so
// latency is attributed to the channel that actually served it. Attempts that
// start after a first byte was already sent (mid-stream retries) must not be
// passed here: their latency was measured on the earlier attempt.
func RecordAttempt(ctx context.Context, channelID int, startedAt time.Time, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) {
	state := active.Load()
	if state == nil || info == nil || !info.IsStream || info.IsChannelTest || channelID <= 0 {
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
	state.record(now, channelID, latencyMs, hasFirstByte)
}

// record adds one streamed-request sample to the minute bucket containing now.
// latencyMs is the first-byte wait, or the whole attempt when no first byte ever
// arrived. A sample is slow when it exceeds thresholdMs; only a real first byte
// within the threshold proves the channel is healthy again, so a fast rejection
// that never produced a byte neither trips nor resets the streak.
func (state *samplingState) record(now time.Time, channelID int, latencyMs int64, hasFirstByte bool) {
	if channelID <= 0 {
		return
	}
	counters := state.bucketCounters(now.Unix()-now.Unix()%bucketSeconds, channelID)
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
	streak := state.channelStreak(channelID)
	if latencyMs > state.thresholdMs {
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

func (state *samplingState) bucketCounters(bucketTs int64, channelID int) *channelCounters {
	value, ok := state.buckets.Load(bucketTs)
	if !ok {
		value, _ = state.buckets.LoadOrStore(bucketTs, &minuteBucket{})
	}
	bucket := value.(*minuteBucket)
	raw, ok := bucket.channels.Load(channelID)
	if !ok {
		raw, _ = bucket.channels.LoadOrStore(channelID, &channelCounters{})
	}
	return raw.(*channelCounters)
}

func (state *samplingState) channelStreak(channelID int) *atomic.Int64 {
	if value, ok := state.streaks.Load(channelID); ok {
		return value.(*atomic.Int64)
	}
	value, _ := state.streaks.LoadOrStore(channelID, &atomic.Int64{})
	return value.(*atomic.Int64)
}

// Snapshot covers at least Window and every minute since the previous check.
// Only snapshots discard buckets, so a late run can still inspect samples from
// the notification and scheduling gap. Whole-minute buckets may overlap at the
// boundary, preserving the existing sliding-window precision.
func Snapshot(now time.Time) WindowSnapshot {
	if state := active.Load(); state != nil {
		return state.snapshot(now)
	}
	return WindowSnapshot{Channels: []ChannelStat{}, StartedAt: now.Add(-Window), EndedAt: now}
}

func (state *samplingState) snapshot(now time.Time) WindowSnapshot {
	state.snapshotMu.Lock()
	defer state.snapshotMu.Unlock()
	startedAt := now.Add(-Window)
	if !state.lastSnapshot.IsZero() && state.lastSnapshot.Before(startedAt) {
		startedAt = state.lastSnapshot
	}
	if now.After(state.lastSnapshot) {
		state.lastSnapshot = now
	}
	cutoff := startedAt.Unix()
	oldest := cutoff - cutoff%bucketSeconds
	merged := map[int]*ChannelStat{}
	ttftSums := map[int]int64{}
	ttftCounts := map[int]int64{}
	state.buckets.Range(func(key, value any) bool {
		bucketTs := key.(int64)
		if bucketTs < oldest {
			state.buckets.Delete(key)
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
			state.streaks.Delete(channelID)
			continue
		}
		if count := ttftCounts[channelID]; count > 0 {
			stat.AvgTtftMs = ttftSums[channelID] / count
		}
		if streak, ok := state.streaks.Load(channelID); ok {
			stat.ConsecutiveSlow = streak.(*atomic.Int64).Load()
		}
		stats = append(stats, *stat)
	}
	state.streaks.Range(func(key, _ any) bool {
		if _, ok := merged[key.(int)]; !ok {
			state.streaks.Delete(key)
		}
		return true
	})
	sort.Slice(stats, func(i, j int) bool { return stats[i].ChannelID < stats[j].ChannelID })
	return WindowSnapshot{
		Channels: stats, StartedAt: startedAt, EndedAt: now,
		ThresholdSeconds: int(state.thresholdMs / 1000),
	}
}
