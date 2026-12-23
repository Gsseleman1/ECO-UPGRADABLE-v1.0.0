package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// cmdObservability handles:
//
//	popdeploy observability metrics [--history] [--limit 24] [--json]
//	popdeploy observability snapshot [--json]
func cmdObservability(args []string, env Env, configPath string) error {
	if len(args) == 0 {
		return errors.New("usage: popdeploy observability <metrics|snapshot|retention|prune> [flags]")
	}
	switch args[0] {
	case "metrics":
		return cmdObservabilityMetrics(args[1:], env, configPath)
	case "snapshot":
		return cmdObservabilitySnapshot(args[1:], env, configPath)
	case "retention":
		return cmdObservabilityRetention(args[1:], env, configPath)
	case "prune":
		return cmdObservabilityPrune(args[1:], env, configPath)
	default:
		return fmt.Errorf("unknown observability subcommand %q (expected metrics, snapshot, retention, or prune)", args[0])
	}
}

func cmdObservabilityMetrics(args []string, env Env, configPath string) error {
	fs := newFlagSet("observability metrics", env)
	history := fs.Bool("history", false, "show durable hourly metric rollups")
	limit := fs.Int("limit", 24, "maximum rollup buckets (with --history)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}

	if *history {
		var res struct {
			Rollups []struct {
				ID               string  `json:"id"`
				BucketStart      string  `json:"bucket_start"`
				WindowMinutes    int     `json:"window_minutes"`
				TotalRequests    int64   `json:"total_requests"`
				Status2xx        int64   `json:"status_2xx"`
				Status4xx        int64   `json:"status_4xx"`
				Status5xx        int64   `json:"status_5xx"`
				P95LatencyMs     float64 `json:"p95_latency_ms"`
				JobsCompleted    int64   `json:"jobs_completed"`
				JobsFailed       int64   `json:"jobs_failed"`
				JobsDeadLettered int64   `json:"jobs_dead_lettered"`
			} `json:"rollups"`
			Count   int    `json:"count"`
			Backend string `json:"backend"`
		}
		path := fmt.Sprintf("/api/v1/observability/metrics/history?limit=%d", *limit)
		if err := call(context.Background(), http.MethodGet, cfg.APIURL, path, cfg.Token, nil, &res); err != nil {
			return err
		}
		if *asJSON {
			printJSON(env.Stdout, res)
			return nil
		}
		rows := make([][]string, 0, len(res.Rollups))
		for _, r := range res.Rollups {
			rows = append(rows, []string{
				shortTime(r.BucketStart),
				fmt.Sprintf("%dm", r.WindowMinutes),
				fmt.Sprint(r.TotalRequests),
				fmt.Sprintf("%d / %d / %d", r.Status2xx, r.Status4xx, r.Status5xx),
				fmt.Sprintf("%.2f ms", r.P95LatencyMs),
				fmt.Sprintf("%d ok / %d fail / %d dlq", r.JobsCompleted, r.JobsFailed, r.JobsDeadLettered),
			})
		}
		printTable(env.Stdout, []string{"BUCKET", "WINDOW", "REQUESTS", "2XX/4XX/5XX", "P95", "JOBS"}, rows)
		return nil
	}

	var snap map[string]any
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/observability/metrics", cfg.Token, nil, &snap); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, snap)
		return nil
	}
	httpMap, _ := snap["http"].(map[string]any)
	latMap, _ := snap["latency"].(map[string]any)
	rtMap, _ := snap["runtime"].(map[string]any)
	statusMap, _ := httpMap["by_status_class"].(map[string]any)
	fmt.Fprintf(env.Stdout, "HTTP Requests: %v (2xx=%v 4xx=%v 5xx=%v)\n",
		httpMap["total"], statusMap["2xx"], statusMap["4xx"], statusMap["5xx"])
	fmt.Fprintf(env.Stdout, "Latency:       p50=%vms  p95=%vms  avg=%vms\n",
		latMap["p50_ms"], latMap["p95_ms"], latMap["avg_ms"])
	fmt.Fprintf(env.Stdout, "Runtime:       uptime=%vs  goroutines=%v  heap=%v MB\n",
		rtMap["uptime_seconds"], rtMap["goroutines"], rtMap["heap_alloc_mb"])
	return nil
}

func cmdObservabilitySnapshot(args []string, env Env, configPath string) error {
	fs := newFlagSet("observability snapshot", env)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res map[string]any
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/observability/metrics/snapshot", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	rollup, _ := res["rollup"].(map[string]any)
	fmt.Fprintf(env.Stdout, "Metrics snapshot saved: %v (bucket=%v, requests=%v, p95=%vms)\n",
		rollup["id"], rollup["bucket_start"], rollup["total_requests"], rollup["p95_latency_ms"])
	return nil
}
