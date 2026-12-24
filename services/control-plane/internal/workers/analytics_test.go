package workers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudflareAnalyticsClient_LiveSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("want POST, got %s", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer cf_test_tok" {
			t.Errorf("unexpected auth header: %s", got)
		}
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		vars := req["variables"].(map[string]any)
		if vars["accountTag"] != "acct_123" || vars["scriptName"] != "edge-commerce-api" {
			t.Errorf("unexpected variables: %+v", vars)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"viewer": {
					"accounts": [{
						"workersInvocationsAdaptive": [
							{
								"dimensions": { "datetimeHour": "2026-12-24T20:00:00Z", "scriptName": "edge-commerce-api" },
								"sum": { "requests": 1000, "errors": 5, "subrequests": 320 },
								"quantiles": { "cpuTimeP50": 1500, "cpuTimeP99": 4200, "durationP50": 12.5, "durationP99": 48.0 }
							},
							{
								"dimensions": { "datetimeHour": "2026-12-24T21:00:00Z", "scriptName": "edge-commerce-api" },
								"sum": { "requests": 500, "errors": 10, "subrequests": 180 },
								"quantiles": { "cpuTimeP50": 2100, "cpuTimeP99": 6500, "durationP50": 18.0, "durationP99": 62.5 }
							}
						]
					}]
				}
			}
		}`))
	}))
	defer srv.Close()

	client := NewCloudflareAnalyticsClient("acct_123", "cf_test_tok")
	client.GraphQLURL = srv.URL

	totals, series, err := client.QueryWorkerMetrics(context.Background(), "edge-commerce-api", "24h")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(series) != 2 {
		t.Fatalf("want 2 series buckets, got %d", len(series))
	}
	if totals.Requests != 1500 || totals.Errors != 15 || totals.Subrequests != 500 {
		t.Fatalf("unexpected totals: %+v", totals)
	}
	if totals.ErrorRate != 1.0 {
		t.Fatalf("want error rate 1.0, got %v", totals.ErrorRate)
	}
	if totals.CPUTimeP99Ms != 6.5 {
		t.Fatalf("want cpu p99 6.5ms, got %v", totals.CPUTimeP99Ms)
	}
}

func TestCloudflareAnalyticsClient_ErrorHandling(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":[{"message":"Authentication error: Analytics:Read required"}]}`))
	}))
	defer srv.Close()

	client := NewCloudflareAnalyticsClient("acct_123", "bad_tok")
	client.GraphQLURL = srv.URL

	_, _, err := client.QueryWorkerMetrics(context.Background(), "edge-commerce-api", "1h")
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("expected HTTP 403 error, got %v", err)
	}
}

func TestBuildStubMetrics_Windows(t *testing.T) {
	for _, tc := range []struct {
		win   string
		wantN int
	}{
		{"1h", 12},
		{"24h", 24},
		{"7d", 14},
		{"invalid", 24},
	} {
		res := BuildStubMetrics("prj_edge_01", "edge-commerce-api", "https://edge-commerce-api.popdeploy.workers.dev", tc.win)
		if res.Source != "stub" {
			t.Fatalf("window %s: want source=stub, got %s", tc.win, res.Source)
		}
		if len(res.Series) != tc.wantN {
			t.Fatalf("window %s: want %d buckets, got %d", tc.win, tc.wantN, len(res.Series))
		}
		if res.Totals.Requests <= 0 {
			t.Fatalf("window %s: expected positive stub requests", tc.win)
		}
	}
}
