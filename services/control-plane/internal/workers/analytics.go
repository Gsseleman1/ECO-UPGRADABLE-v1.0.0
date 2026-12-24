package workers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

const DefaultCloudflareGraphQLURL = "https://api.cloudflare.com/client/v4/graphql"

// WorkerMetricsBucket is one time-series point for Worker invocations.
type WorkerMetricsBucket struct {
	Timestamp     time.Time `json:"timestamp"`
	Requests      int64     `json:"requests"`
	Errors        int64     `json:"errors"`
	Subrequests   int64     `json:"subrequests"`
	CPUTimeP50Ms  float64   `json:"cpu_time_p50_ms"`
	CPUTimeP99Ms  float64   `json:"cpu_time_p99_ms"`
	DurationP50Ms float64   `json:"duration_p50_ms"`
	DurationP99Ms float64   `json:"duration_p99_ms"`
}

// WorkerMetricsTotals aggregates invocations over the requested window.
type WorkerMetricsTotals struct {
	Requests      int64   `json:"requests"`
	Errors        int64   `json:"errors"`
	ErrorRate     float64 `json:"error_rate"`
	Subrequests   int64   `json:"subrequests"`
	CPUTimeP50Ms  float64 `json:"cpu_time_p50_ms"`
	CPUTimeP99Ms  float64 `json:"cpu_time_p99_ms"`
	DurationP50Ms float64 `json:"duration_p50_ms"`
	DurationP99Ms float64 `json:"duration_p99_ms"`
}

// WorkerMetricsResponse is returned by GET /api/v1/projects/{projectId}/workers/metrics.
type WorkerMetricsResponse struct {
	ProjectID   string                `json:"project_id"`
	WorkerName  string                `json:"worker_name"`
	WorkerURL   string                `json:"worker_url"`
	Window      string                `json:"window"`
	Source      string                `json:"source"` // cloudflare_live | stub
	Warning     string                `json:"warning,omitempty"`
	Totals      WorkerMetricsTotals   `json:"totals"`
	Series      []WorkerMetricsBucket `json:"series"`
	GeneratedAt time.Time             `json:"generated_at"`
}

// CloudflareAnalyticsClient queries Cloudflare's GraphQL Analytics API for Worker metrics.
type CloudflareAnalyticsClient struct {
	GraphQLURL string
	AccountID  string
	APIToken   string
	HTTPClient *http.Client
}

func NewCloudflareAnalyticsClient(accountID, apiToken string) *CloudflareAnalyticsClient {
	return &CloudflareAnalyticsClient{
		GraphQLURL: DefaultCloudflareGraphQLURL,
		AccountID:  strings.TrimSpace(accountID),
		APIToken:   strings.TrimSpace(apiToken),
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *CloudflareAnalyticsClient) Configured() bool {
	return c != nil && c.AccountID != "" && c.APIToken != ""
}

// NormalizeWindow validates window ("1h" | "24h" | "7d"), defaulting to "24h".
func NormalizeWindow(w string) (string, time.Duration, int) {
	switch strings.ToLower(strings.TrimSpace(w)) {
	case "1h":
		return "1h", time.Hour, 12
	case "7d":
		return "7d", 7 * 24 * time.Hour, 14
	default:
		return "24h", 24 * time.Hour, 24
	}
}

type cfGraphQLRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type cfGraphQLResponse struct {
	Data struct {
		Viewer struct {
			Accounts []struct {
				WorkersInvocationsAdaptive []struct {
					Dimensions struct {
						Datetime        string `json:"datetime"`
						DatetimeHour    string `json:"datetimeHour"`
						DatetimeFiveMin string `json:"datetimeFiveMinutes"`
						ScriptName      string `json:"scriptName"`
					} `json:"dimensions"`
					Sum struct {
						Requests    int64 `json:"requests"`
						Errors      int64 `json:"errors"`
						Subrequests int64 `json:"subrequests"`
					} `json:"sum"`
					Quantiles struct {
						CPUTimeP50  float64 `json:"cpuTimeP50"`
						CPUTimeP99  float64 `json:"cpuTimeP99"`
						DurationP50 float64 `json:"durationP50"`
						DurationP99 float64 `json:"durationP99"`
					} `json:"quantiles"`
				} `json:"workersInvocationsAdaptive"`
			} `json:"accounts"`
		} `json:"viewer"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// QueryWorkerMetrics fetches live metrics from Cloudflare GraphQL Analytics API.
func (c *CloudflareAnalyticsClient) QueryWorkerMetrics(ctx context.Context, scriptName, window string) (WorkerMetricsTotals, []WorkerMetricsBucket, error) {
	if !c.Configured() {
		return WorkerMetricsTotals{}, nil, fmt.Errorf("cloudflare analytics client not configured")
	}
	win, dur, _ := NormalizeWindow(window)
	now := time.Now().UTC()
	since := now.Add(-dur)

	timeDim := "datetimeHour"
	if win == "1h" {
		timeDim = "datetimeFiveMinutes"
	}

	query := fmt.Sprintf(`
query WorkerMetrics($accountTag: String!, $scriptName: String!, $since: Time!, $until: Time!) {
  viewer {
    accounts(filter: { accountTag: $accountTag }) {
      workersInvocationsAdaptive(
        limit: 200
        filter: {
          scriptName: $scriptName
          datetime_geq: $since
          datetime_leq: $until
        }
        orderBy: [%s_ASC]
      ) {
        dimensions {
          %s
          scriptName
        }
        sum {
          requests
          errors
          subrequests
        }
        quantiles {
          cpuTimeP50
          cpuTimeP99
          durationP50
          durationP99
        }
      }
    }
  }
}`, timeDim, timeDim)

	payload := cfGraphQLRequest{
		Query: query,
		Variables: map[string]any{
			"accountTag": c.AccountID,
			"scriptName": scriptName,
			"since":      since.Format(time.RFC3339),
			"until":      now.Format(time.RFC3339),
		},
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return WorkerMetricsTotals{}, nil, err
	}

	endpoint := c.GraphQLURL
	if endpoint == "" {
		endpoint = DefaultCloudflareGraphQLURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return WorkerMetricsTotals{}, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIToken)
	req.Header.Set("Content-Type", "application/json")

	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return WorkerMetricsTotals{}, nil, fmt.Errorf("cloudflare graphql request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return WorkerMetricsTotals{}, nil, fmt.Errorf("cloudflare graphql HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed cfGraphQLResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return WorkerMetricsTotals{}, nil, fmt.Errorf("decode cloudflare graphql response: %w", err)
	}
	if len(parsed.Errors) > 0 {
		msgs := make([]string, 0, len(parsed.Errors))
		for _, e := range parsed.Errors {
			if e.Message != "" {
				msgs = append(msgs, e.Message)
			}
		}
		return WorkerMetricsTotals{}, nil, fmt.Errorf("cloudflare graphql error: %s", strings.Join(msgs, "; "))
	}

	series := make([]WorkerMetricsBucket, 0)
	var totals WorkerMetricsTotals
	var cpuP50Sum, cpuP99Max, durP50Sum, durP99Max float64
	var nonEmptyBuckets int

	for _, acct := range parsed.Data.Viewer.Accounts {
		for _, row := range acct.WorkersInvocationsAdaptive {
			tsStr := row.Dimensions.DatetimeHour
			if tsStr == "" {
				tsStr = row.Dimensions.DatetimeFiveMin
			}
			if tsStr == "" {
				tsStr = row.Dimensions.Datetime
			}
			ts, err := time.Parse(time.RFC3339, tsStr)
			if err != nil {
				ts = now
			}
			// Cloudflare reports cpuTime in microseconds; convert to milliseconds if > 1000 or keep ms when already ms.
			cpuP50Ms := normalizeMicrosToMs(row.Quantiles.CPUTimeP50)
			cpuP99Ms := normalizeMicrosToMs(row.Quantiles.CPUTimeP99)
			durP50Ms := round2(row.Quantiles.DurationP50)
			durP99Ms := round2(row.Quantiles.DurationP99)

			b := WorkerMetricsBucket{
				Timestamp:     ts,
				Requests:      row.Sum.Requests,
				Errors:        row.Sum.Errors,
				Subrequests:   row.Sum.Subrequests,
				CPUTimeP50Ms:  cpuP50Ms,
				CPUTimeP99Ms:  cpuP99Ms,
				DurationP50Ms: durP50Ms,
				DurationP99Ms: durP99Ms,
			}
			series = append(series, b)
			totals.Requests += b.Requests
			totals.Errors += b.Errors
			totals.Subrequests += b.Subrequests
			if b.Requests > 0 {
				cpuP50Sum += b.CPUTimeP50Ms
				durP50Sum += b.DurationP50Ms
				if b.CPUTimeP99Ms > cpuP99Max {
					cpuP99Max = b.CPUTimeP99Ms
				}
				if b.DurationP99Ms > durP99Max {
					durP99Max = b.DurationP99Ms
				}
				nonEmptyBuckets++
			}
		}
	}

	sort.Slice(series, func(i, j int) bool { return series[i].Timestamp.Before(series[j].Timestamp) })
	if totals.Requests > 0 {
		totals.ErrorRate = round2((float64(totals.Errors) / float64(totals.Requests)) * 100)
	}
	if nonEmptyBuckets > 0 {
		totals.CPUTimeP50Ms = round2(cpuP50Sum / float64(nonEmptyBuckets))
		totals.CPUTimeP99Ms = round2(cpuP99Max)
		totals.DurationP50Ms = round2(durP50Sum / float64(nonEmptyBuckets))
		totals.DurationP99Ms = round2(durP99Max)
	}
	return totals, series, nil
}

func normalizeMicrosToMs(v float64) float64 {
	if v <= 0 {
		return 0
	}
	// Cloudflare workersInvocationsAdaptive cpuTime quantiles are in microseconds (e.g., 1200 us = 1.2 ms).
	return round2(v / 1000.0)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// BuildStubMetrics returns deterministic, clearly labeled simulated metrics for stub mode.
func BuildStubMetrics(projectID, workerName, workerURL, window string) WorkerMetricsResponse {
	win, dur, count := NormalizeWindow(window)
	now := time.Now().UTC().Truncate(time.Minute)
	step := dur / time.Duration(count)

	h := fnv.New32a()
	_, _ = h.Write([]byte(projectID + ":" + workerName + ":" + win))
	seed := int64(h.Sum32())

	baseReqs := int64(180)
	if win == "1h" {
		baseReqs = 45
	} else if win == "7d" {
		baseReqs = 1400
	}

	series := make([]WorkerMetricsBucket, 0, count)
	var totals WorkerMetricsTotals
	var cpuP50Sum, durP50Sum, cpuP99Max, durP99Max float64

	for i := 0; i < count; i++ {
		ts := now.Add(-dur + time.Duration(i+1)*step)
		wave := int64(((seed + int64(i*37)) % 90) + 15)
		reqs := baseReqs + wave
		errs := int64(0)
		if (seed+int64(i))%5 == 0 {
			errs = 1 + (wave % 3)
		}
		subs := reqs/3 + (wave % 12)
		cpuP50 := round2(0.8 + float64((seed+int64(i*7))%14)/10.0)
		cpuP99 := round2(cpuP50*3.2 + 1.4)
		durP50 := round2(14.0 + float64((seed+int64(i*11))%18))
		durP99 := round2(durP50*2.4 + 12.0)

		series = append(series, WorkerMetricsBucket{
			Timestamp:     ts,
			Requests:      reqs,
			Errors:        errs,
			Subrequests:   subs,
			CPUTimeP50Ms:  cpuP50,
			CPUTimeP99Ms:  cpuP99,
			DurationP50Ms: durP50,
			DurationP99Ms: durP99,
		})
		totals.Requests += reqs
		totals.Errors += errs
		totals.Subrequests += subs
		cpuP50Sum += cpuP50
		durP50Sum += durP50
		if cpuP99 > cpuP99Max {
			cpuP99Max = cpuP99
		}
		if durP99 > durP99Max {
			durP99Max = durP99
		}
	}

	if totals.Requests > 0 {
		totals.ErrorRate = round2((float64(totals.Errors) / float64(totals.Requests)) * 100)
	}
	totals.CPUTimeP50Ms = round2(cpuP50Sum / float64(count))
	totals.CPUTimeP99Ms = round2(cpuP99Max)
	totals.DurationP50Ms = round2(durP50Sum / float64(count))
	totals.DurationP99Ms = round2(durP99Max)

	return WorkerMetricsResponse{
		ProjectID:   projectID,
		WorkerName:  workerName,
		WorkerURL:   workerURL,
		Window:      win,
		Source:      "stub",
		Totals:      totals,
		Series:      series,
		GeneratedAt: time.Now().UTC(),
	}
}
