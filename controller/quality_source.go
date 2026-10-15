package controller

import (
	"container/list"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
)

const qualityRemoteMaxBody = 8 << 20
const qualityRemoteMaxCache = 64 << 20
const qualityRemoteFreshness = 15 * time.Second

type qualityPublicTest struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Model           string `json:"model"`
	Group           string `json:"group"`
	IntervalMinutes int    `json:"interval_minutes"`
	Enabled         bool   `json:"enabled"`
	NextRunAt       int64  `json:"next_run_at"`
	LatestStatus    string `json:"latest_status"`
	LatestAt        int64  `json:"latest_at"`
}

// A separate export view prevents future administrator fields from leaking
// into the anonymous feed or an imported response.
type qualityPublicResult struct {
	ID             int64  `json:"id"`
	TestID         int64  `json:"test_id"`
	Name           string `json:"name"`
	Model          string `json:"model"`
	Group          string `json:"group"`
	Prompt         string `json:"prompt"`
	ExpectedAnswer string `json:"expected_answer"`
	Answer         string `json:"answer"`
	Status         string `json:"status"`
	Verdict        string `json:"verdict"`
	Reason         string `json:"reason"`
	FailureStage   string `json:"failure_stage"`
	StartedAt      int64  `json:"started_at"`
	FinishedAt     int64  `json:"finished_at"`
	DurationMS     int64  `json:"duration_ms"`
	AutoStatus     string `json:"auto_status"`
	ReviewedAt     int64  `json:"reviewed_at"`
}

type qualityPublicSummary struct {
	Counts        map[string]int64         `json:"counts"`
	NextRunAt     int64                    `json:"next_run_at"`
	Timeline      map[string][]qualitySlot `json:"timeline"`
	TimelineStart int64                    `json:"timeline_start"`
	ServerTime    int64                    `json:"server_time"`
}

type qualityPublicHistory struct {
	Items    []qualityPublicResult `json:"items"`
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
}

func newQualityPublicResult(result model.QualityResult) qualityPublicResult {
	return qualityPublicResult{
		ID: result.ID, TestID: result.TestID, Name: result.Name, Model: result.Model, Group: result.Group,
		Prompt: result.Prompt, ExpectedAnswer: result.ExpectedAnswer, Answer: result.Answer,
		Status: result.Status, Verdict: result.Verdict, Reason: result.Reason, FailureStage: result.FailureStage,
		StartedAt: result.StartedAt, FinishedAt: result.FinishedAt, DurationMS: result.DurationMS,
		AutoStatus: result.AutoStatus, ReviewedAt: result.ReviewedAt,
	}
}

func GetQualitySource(c *gin.Context) {
	source, err := model.GetQualitySource()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !c.GetBool("quality_admin") {
		common.ApiSuccess(c, gin.H{"source_id": qualitySourceID(source.RemoteURL)})
		return
	}
	common.ApiSuccess(c, source)
}

// Public readers only need a stable cache identity, never the source address.
func qualitySourceID(remoteURL string) string {
	if remoteURL == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(remoteURL)))
}

func SaveQualitySource(c *gin.Context) {
	var source model.QualitySource
	if err := common.DecodeJson(c.Request.Body, &source); err != nil {
		qualityError(c, http.StatusBadRequest, "Invalid quality data source")
		return
	}
	if err := model.SaveQualitySource(&source); err != nil {
		common.ApiError(c, err)
		return
	}
	qualityMirror.reset()
	common.ApiSuccess(c, source)
}

func requireLocalQualitySource(c *gin.Context) bool {
	err := model.RequireLocalQualitySource()
	if errors.Is(err, model.ErrQualityRemoteReadOnly) {
		qualityError(c, http.StatusConflict, err.Error())
		return false
	}
	if err != nil {
		common.ApiError(c, err)
		return false
	}
	return true
}

func QualityShareContext(c *gin.Context) {
	source, err := model.GetQualitySource()
	if err != nil {
		common.ApiError(c, err)
		c.Abort()
		return
	}
	if !source.ShareEnabled || source.RemoteURL != "" {
		qualityError(c, http.StatusForbidden, "Quality result sharing is disabled")
		c.Abort()
		return
	}
	c.Set("quality_admin", false)
	c.Set("quality_share", true)
	c.Header("X-Quality-Share-Version", "1")
	c.Next()
}

type qualityRemoteStatus struct {
	RemoteURL     string `json:"remote_url,omitempty"`
	SourceID      string `json:"source_id,omitempty"`
	LastSuccessAt int64  `json:"last_success_at"`
	Stale         bool   `json:"stale"`
	Error         string `json:"error"`
}

func serveRemoteQuality(c *gin.Context, path string) bool {
	if c.GetBool("quality_share") {
		return false
	}
	source, err := model.GetQualitySource()
	if err != nil {
		common.ApiError(c, err)
		return true
	}
	if source.RemoteURL == "" {
		return false
	}
	query := make(url.Values)
	for _, key := range []string{"test_id", "model", "status", "from", "to", "page", "page_size"} {
		if value := c.Query(key); value != "" {
			query.Set(key, value)
		}
	}
	response, err := qualityMirror.read(c.Request.Context(), source.RemoteURL, path, query, c.Query("refresh") == "1")
	status := qualityRemoteStatus{RemoteURL: source.RemoteURL, LastSuccessAt: response.FetchedAt, Stale: err != nil}
	if err != nil {
		status.Error = err.Error()
	}
	if !c.GetBool("quality_admin") {
		status.RemoteURL = ""
		status.SourceID = qualitySourceID(source.RemoteURL)
		if err != nil {
			status.Error = "Oops! Something went wrong"
		}
	}
	if len(response.Data) == 0 {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": status.Error, "source": status})
		return true
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": response.Data, "source": status})
	return true
}

type qualityRemoteResponse struct {
	Data      common.RawMessage
	FetchedAt int64
	CheckedAt time.Time
	Error     string
}

type qualityRemoteEntry struct {
	Key      string
	Response qualityRemoteResponse
}

type qualityRemoteCache struct {
	mu         sync.Mutex
	entries    map[string]*list.Element
	order      list.List
	bytes      int
	generation uint64
	flights    singleflight.Group
	client     *http.Client
}

var qualityMirror = &qualityRemoteCache{}

func (cache *qualityRemoteCache) reset() {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.entries = nil
	cache.order.Init()
	cache.bytes = 0
	cache.generation++
}

func (cache *qualityRemoteCache) get(key string) (qualityRemoteResponse, uint64) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if element := cache.entries[key]; element != nil {
		cache.order.MoveToFront(element)
		return element.Value.(qualityRemoteEntry).Response, cache.generation
	}
	return qualityRemoteResponse{}, cache.generation
}

func (cache *qualityRemoteCache) store(key string, response qualityRemoteResponse, generation uint64) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	// A response started before a source change must not repopulate the cache.
	if generation != cache.generation {
		return
	}
	if cache.entries == nil {
		cache.entries = make(map[string]*list.Element)
	}
	if previous := cache.entries[key]; previous != nil {
		cache.bytes -= len(previous.Value.(qualityRemoteEntry).Response.Data) + len(key)
		cache.order.Remove(previous)
	}
	cache.entries[key] = cache.order.PushFront(qualityRemoteEntry{Key: key, Response: response})
	cache.bytes += len(response.Data) + len(key)
	for cache.bytes > qualityRemoteMaxCache || len(cache.entries) > 128 {
		oldest := cache.order.Back()
		entry := oldest.Value.(qualityRemoteEntry)
		cache.bytes -= len(entry.Response.Data) + len(entry.Key)
		delete(cache.entries, entry.Key)
		cache.order.Remove(oldest)
	}
}

func (cache *qualityRemoteCache) read(ctx context.Context, baseURL, path string, query url.Values, refresh bool) (qualityRemoteResponse, error) {
	address, err := url.JoinPath(baseURL, "api/quality-test-share", path)
	if err != nil {
		return qualityRemoteResponse{}, errors.New("Invalid quality source address")
	}
	if encoded := query.Encode(); encoded != "" {
		address += "?" + encoded
	}
	cached, generation := cache.get(address)
	if !refresh && time.Since(cached.CheckedAt) < qualityRemoteFreshness {
		if cached.Error != "" {
			return cached, errors.New(cached.Error)
		}
		return cached, nil
	}
	flight := cache.flights.DoChan(fmt.Sprintf("%d:%s", generation, address), func() (any, error) {
		previous, currentGeneration := cache.get(address)
		if !refresh && time.Since(previous.CheckedAt) < qualityRemoteFreshness {
			if previous.Error != "" {
				return previous, errors.New(previous.Error)
			}
			return previous, nil
		}
		// Readers share one fetch; closing the first browser must not cancel it
		// for everyone else. The independent deadline still bounds its lifetime.
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		data, fetchErr := cache.fetch(fetchCtx, address, path)
		response := previous
		response.CheckedAt = time.Now()
		if fetchErr == nil {
			response.Data = data
			response.FetchedAt = response.CheckedAt.Unix()
			response.Error = ""
		} else {
			response.Error = fetchErr.Error()
		}
		if len(response.Data) > 0 && currentGeneration == generation {
			cache.store(address, response, generation)
		}
		return response, fetchErr
	})
	select {
	case result := <-flight:
		if result.Val == nil {
			return cached, result.Err
		}
		return result.Val.(qualityRemoteResponse), result.Err
	case <-ctx.Done():
		return cached, ctx.Err()
	}
}

func (cache *qualityRemoteCache) fetch(ctx context.Context, address, path string) (common.RawMessage, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("Invalid quality source address")
	}
	request.Header.Set("Accept", "application/json")
	client := cache.client
	if client == nil {
		// Only administrators configure this deployment target, just like an
		// upstream provider address; private deployments remain supported.
		client = service.GetHttpClient()
	}
	if client == nil {
		return nil, errors.New("Quality source HTTP client is unavailable")
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("Could not read remote quality results: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Remote quality source returned HTTP %d", response.StatusCode)
	}
	if response.Header.Get("X-Quality-Share-Version") != "1" {
		return nil, errors.New("Remote instance does not provide a compatible quality feed")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, qualityRemoteMaxBody+1))
	if err != nil {
		return nil, errors.New("Could not read remote quality response")
	}
	if len(body) > qualityRemoteMaxBody {
		return nil, errors.New("Remote quality response exceeds 8 MiB")
	}
	var envelope struct {
		Success bool              `json:"success"`
		Data    common.RawMessage `json:"data"`
	}
	if err := common.Unmarshal(body, &envelope); err != nil || !envelope.Success || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return nil, errors.New("Remote quality source returned an invalid response")
	}
	// Decode through the same public views even for administrator readers.
	// An incorrectly configured source cannot import credentials or reviews.
	var data any
	switch {
	case path == "":
		data = &[]qualityPublicTest{}
	case path == "summary":
		data = &qualityPublicSummary{}
	case path == "results":
		data = &qualityPublicHistory{}
	case strings.HasPrefix(path, "results/"):
		data = &qualityPublicResult{}
	default:
		return nil, errors.New("Invalid quality feed path")
	}
	if err := common.Unmarshal(envelope.Data, data); err != nil {
		return nil, errors.New("Remote quality source returned an invalid response")
	}
	var invalid bool
	switch payload := data.(type) {
	case *[]qualityPublicTest:
		invalid = *payload == nil
	case *qualityPublicSummary:
		invalid = payload.Counts == nil || payload.Timeline == nil
	case *qualityPublicHistory:
		invalid = payload.Items == nil || payload.Total < 0 || payload.Page < 1 || payload.PageSize < 1 || payload.PageSize > 100
	case *qualityPublicResult:
		invalid = payload.ID <= 0 || payload.TestID <= 0
	}
	if invalid {
		return nil, errors.New("Remote quality source returned an invalid response")
	}
	return common.Marshal(data)
}
