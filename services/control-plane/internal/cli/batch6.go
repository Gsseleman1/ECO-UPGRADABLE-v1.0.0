package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultConfigPath returns ~/.eco/config.json (falls back to ./.eco/config.json if no home).
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".eco", "config.json")
}

// ResolveConfigPath resolves the config path: --config flag > ECO_CONFIG_PATH > ~/.eco/config.json.
// When the new default does not exist but a legacy ~/.config/eco-cli/config.json from
// eco-cli <= 0.5 does, the legacy file is still read so existing logins keep working.
func ResolveConfigPath(flagPath string, getenv func(string) string) string {
	if flagPath != "" {
		return flagPath
	}
	if getenv != nil {
		if p := strings.TrimSpace(getenv("ECO_CONFIG_PATH")); p != "" {
			return p
		}
	}
	def := DefaultConfigPath()
	if _, err := os.Stat(def); errors.Is(err, os.ErrNotExist) {
		if home, herr := os.UserHomeDir(); herr == nil {
			legacy := filepath.Join(home, ".config", "eco-cli", "config.json")
			if _, lerr := os.Stat(legacy); lerr == nil {
				return legacy
			}
		}
	}
	return def
}

type logEntryView struct {
	ID        string         `json:"id"`
	Timestamp string         `json:"timestamp"`
	Level     string         `json:"level"`
	Component string         `json:"component"`
	RequestID string         `json:"request_id"`
	Message   string         `json:"message"`
	Fields    map[string]any `json:"fields"`
}

func shortTime(s string) string {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Local().Format("2006-01-02 15:04:05")
	}
	return s
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > n {
		return s[:n-1] + "…"
	}
	return s
}

// cmdLogs: popdeploy logs --project <projectId> [--history] [--level] [--component] [--q] [--limit] [--json]
func cmdLogs(args []string, env Env, configPath string) error {
	fs := newFlagSet("logs", env)
	project := fs.String("project", "", "project ID")
	level := fs.String("level", "", "debug|info|warn|error")
	component := fs.String("component", "", "component name")
	q := fs.String("q", "", "substring search")
	history := fs.Bool("history", false, "query durable log history instead of in-memory ring buffer")
	limit := fs.Int("limit", 50, "maximum entries")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("logs requires --project <projectId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	vals := url.Values{}
	if *level != "" {
		vals.Set("level", *level)
	}
	if *component != "" {
		vals.Set("component", *component)
	}
	if *q != "" {
		vals.Set("q", *q)
	}
	vals.Set("limit", fmt.Sprint(*limit))
	endpoint := "/api/v1/projects/" + url.PathEscape(*project) + "/logs?" + vals.Encode()
	if *history {
		vals.Set("project_id", *project)
		endpoint = "/api/v1/observability/logs/history?" + vals.Encode()
	}
	var res struct {
		Logs []logEntryView `json:"logs"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, endpoint, cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res.Logs)
		return nil
	}
	rows := [][]string{}
	for _, l := range res.Logs {
		lvl := l.Level
		switch lvl {
		case "error":
			lvl = red(lvl)
		case "warn":
			lvl = colorize("33", lvl)
		}
		rows = append(rows, []string{shortTime(l.Timestamp), lvl, l.Component, truncate(l.Message, 100)})
	}
	printTable(env.Stdout, []string{"TIME", "LEVEL", "COMPONENT", "MESSAGE"}, rows)
	return nil
}

type webhookView struct {
	ID          string   `json:"id"`
	URL         string   `json:"url"`
	Events      []string `json:"events"`
	Enabled     bool     `json:"enabled"`
	Description string   `json:"description"`
	CreatedAt   string   `json:"created_at"`
}

// cmdWebhooks: popdeploy webhooks list --project <projectId> [--json]
func cmdWebhooks(args []string, env Env, configPath string) error {
	if len(args) == 0 || (args[0] != "list" && args[0] != "ls") {
		return errors.New("usage: popdeploy webhooks list --project <projectId> [--json]")
	}
	fs := newFlagSet("webhooks list", env)
	project := fs.String("project", "", "project ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("webhooks list requires --project <projectId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Webhooks     []webhookView `json:"webhooks"`
		DeliveryMode string        `json:"delivery_mode"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/projects/"+url.PathEscape(*project)+"/webhooks", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res.Webhooks)
		return nil
	}
	rows := [][]string{}
	for _, h := range res.Webhooks {
		state := green("enabled")
		if !h.Enabled {
			state = dim("disabled")
		}
		rows = append(rows, []string{h.ID, h.URL, strings.Join(h.Events, ","), state, h.Description, shortTime(h.CreatedAt)})
	}
	printTable(env.Stdout, []string{"ID", "URL", "EVENTS", "STATE", "DESCRIPTION", "CREATED"}, rows)
	fmt.Fprintln(env.Stdout, dim("delivery mode: "+res.DeliveryMode))
	return nil
}

type jobView struct {
	ID             string  `json:"id"`
	Type           string  `json:"type"`
	Subject        string  `json:"subject"`
	ResourceID     string  `json:"resource_id"`
	Status         string  `json:"status"`
	Attempts       int     `json:"attempts"`
	MaxAttempts    int     `json:"max_attempts"`
	LastError      string  `json:"last_error"`
	NextRetryAt    *string `json:"next_retry_at"`
	DeadLetteredAt *string `json:"dead_lettered_at"`
	DLQReason      string  `json:"dlq_reason"`
	CreatedAt      string  `json:"created_at"`
}

// cmdJobs: popdeploy jobs list --project <projectId> [--status <status>] [--json]
func cmdJobs(args []string, env Env, configPath string) error {
	if len(args) > 0 && args[0] != "list" && args[0] != "ls" {
		return fmt.Errorf("unknown jobs subcommand %q (use list)", args[0])
	}
	if len(args) > 0 {
		args = args[1:]
	}
	fs := newFlagSet("jobs list", env)
	project := fs.String("project", "", "project ID")
	status := fs.String("status", "", "queued|running|completed|failed|dead_letter")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("jobs list requires --project <projectId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Bus  string    `json:"bus"`
		Jobs []jobView `json:"jobs"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/projects/"+url.PathEscape(*project)+"/jobs", cfg.Token, nil, &res); err != nil {
		return err
	}
	jobs := []jobView{}
	for _, j := range res.Jobs {
		if *status == "" || j.Status == *status {
			jobs = append(jobs, j)
		}
	}
	if *asJSON {
		printJSON(env.Stdout, jobs)
		return nil
	}
	rows := [][]string{}
	for _, j := range jobs {
		note := j.LastError
		if j.Status == "dead_letter" && j.DLQReason != "" {
			note = j.DLQReason
		} else if j.NextRetryAt != nil && j.Status == "queued" {
			note = "retry at " + shortTime(*j.NextRetryAt) + " " + note
		}
		st := statusColor(j.Status)
		if j.Status == "dead_letter" {
			st = red(j.Status)
		}
		rows = append(rows, []string{j.ID, j.Type, st, fmt.Sprintf("%d/%d", j.Attempts, j.MaxAttempts), truncate(note, 60), shortTime(j.CreatedAt)})
	}
	printTable(env.Stdout, []string{"ID", "TYPE", "STATUS", "ATTEMPTS", "LAST ERROR / RETRY", "CREATED"}, rows)
	fmt.Fprintln(env.Stdout, dim("bus: "+res.Bus))
	return nil
}

var _ = json.Marshal
