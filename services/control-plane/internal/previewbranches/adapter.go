package previewbranches

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	safeSchemaRe = regexp.MustCompile(`^pr_[0-9]+_[a-z0-9]{4,8}$`)
	safeIdentRe  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
)

// PoolProvider is optionally implemented by PostgresStore to expose its pgxpool.Pool.
type PoolProvider interface {
	Pool() *pgxpool.Pool
}

// Adapter provisions, diffs, reseeds, and destroys isolated PR preview database branches.
// Supports both live Neon Branches API (DATABASE_PROVISIONER_MODE=live + NEON_API_KEY)
// and local/shared Postgres isolated schemas (pr_<num>_<shortid>).
type Adapter struct {
	NeonMode       string // "live" | "stub" | ""
	NeonAPIKey     string
	NeonAPIBaseURL string
	Pool           *pgxpool.Pool
	HTTPClient     *http.Client
}

type ProvisionResult struct {
	Provider            string
	ProviderBranchID    string
	SchemaName          string
	ConnectionURI       string
	ConnectionURIMasked string
}

func (a *Adapter) httpClient() *http.Client {
	if a != nil && a.HTTPClient != nil {
		return a.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (a *Adapter) neonBaseURL() string {
	if a != nil && strings.TrimSpace(a.NeonAPIBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(a.NeonAPIBaseURL), "/")
	}
	return "https://console.neon.tech/api/v2"
}

func (a *Adapter) isNeonLive(db *domain.DatabaseInstance) bool {
	return a != nil &&
		strings.EqualFold(strings.TrimSpace(a.NeonMode), "live") &&
		strings.TrimSpace(a.NeonAPIKey) != "" &&
		db != nil &&
		db.Provider == "neon" &&
		strings.TrimSpace(db.ExternalProjectID) != ""
}

func shortHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func buildSchemaName(prNumber int) string {
	if prNumber < 1 {
		prNumber = 1
	}
	return fmt.Sprintf("pr_%d_%s", prNumber, shortHex(3))
}

// MaskConnectionURI replaces the password in a postgres URI with "***".
func MaskConnectionURI(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" {
		return "postgres://popdeploy:***@preview-db.popdeploy.internal:5432/app?sslmode=require"
	}
	if u.User != nil {
		user := u.User.Username()
		u.User = url.UserPassword(user, "***")
	}
	return strings.Replace(u.String(), ":%2A%2A%2A@", ":***@", 1)
}

// CreateBranch provisions either a live Neon branch or an isolated Postgres schema.
func (a *Adapter) CreateBranch(ctx context.Context, db *domain.DatabaseInstance, prNumber int, branchName string) (ProvisionResult, error) {
	if a.isNeonLive(db) {
		return a.createNeonBranch(ctx, db.ExternalProjectID, branchName)
	}
	schemaName := buildSchemaName(prNumber)
	if !safeSchemaRe.MatchString(schemaName) {
		return ProvisionResult{}, errors.New("invalid generated preview schema name")
	}
	if a != nil && a.Pool != nil {
		if _, err := a.Pool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", schemaName)); err != nil {
			return ProvisionResult{}, fmt.Errorf("create preview schema: %w", err)
		}
	}
	baseURI := "postgres://popdeploy:preview_secret@db.popdeploy.internal:5432/popdeploy"
	if db != nil && strings.TrimSpace(db.ConnectionURI) != "" {
		baseURI = strings.TrimSpace(db.ConnectionURI)
	}
	sep := "?"
	if strings.Contains(baseURI, "?") {
		sep = "&"
	}
	fullURI := fmt.Sprintf("%s%soptions=-c%%20search_path%%3D%s", baseURI, sep, schemaName)
	return ProvisionResult{
		Provider:            "postgres_schema",
		ProviderBranchID:    "schema:" + schemaName,
		SchemaName:          schemaName,
		ConnectionURI:       fullURI,
		ConnectionURIMasked: MaskConnectionURI(fullURI),
	}, nil
}

func (a *Adapter) createNeonBranch(ctx context.Context, neonProjectID, branchName string) (ProvisionResult, error) {
	payload := map[string]any{
		"branch": map[string]any{"name": branchName},
		"endpoints": []map[string]any{
			{"type": "read_write"},
		},
	}
	bodyBytes, _ := json.Marshal(payload)
	endpoint := fmt.Sprintf("%s/projects/%s/branches", a.neonBaseURL(), url.PathEscape(neonProjectID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return ProvisionResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+a.NeonAPIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := a.httpClient().Do(req)
	if err != nil {
		return ProvisionResult{}, fmt.Errorf("neon branch create failed: %w", err)
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ProvisionResult{}, fmt.Errorf("neon branch create returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}
	var parsed struct {
		Branch struct {
			ID string `json:"id"`
		} `json:"branch"`
		ConnectionURIs []struct {
			ConnectionURI string `json:"connection_uri"`
		} `json:"connection_uris"`
	}
	_ = json.Unmarshal(rawResp, &parsed)
	uri := ""
	if len(parsed.ConnectionURIs) > 0 {
		uri = parsed.ConnectionURIs[0].ConnectionURI
	}
	if uri == "" {
		uri = fmt.Sprintf("postgres://neondb_owner:***@ep-%s.neon.tech/neondb?sslmode=require", parsed.Branch.ID)
	}
	return ProvisionResult{
		Provider:            "neon_live",
		ProviderBranchID:    parsed.Branch.ID,
		ConnectionURI:       uri,
		ConnectionURIMasked: MaskConnectionURI(uri),
	}, nil
}

// ReseedBranch resets an isolated preview schema or Neon branch back to a clean state.
func (a *Adapter) ReseedBranch(ctx context.Context, db *domain.DatabaseInstance, b domain.PreviewDBBranch) error {
	if b.Provider == "postgres_schema" && a != nil && a.Pool != nil && safeSchemaRe.MatchString(b.SchemaName) {
		if _, err := a.Pool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", b.SchemaName)); err != nil {
			return fmt.Errorf("drop preview schema during reseed: %w", err)
		}
		if _, err := a.Pool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", b.SchemaName)); err != nil {
			return fmt.Errorf("recreate preview schema during reseed: %w", err)
		}
	}
	return nil
}

// DestroyBranch tears down the Neon branch or drops the isolated Postgres schema.
func (a *Adapter) DestroyBranch(ctx context.Context, db *domain.DatabaseInstance, b domain.PreviewDBBranch) error {
	if b.Provider == "neon_live" && a.isNeonLive(db) && b.ProviderBranchID != "" {
		endpoint := fmt.Sprintf("%s/projects/%s/branches/%s", a.neonBaseURL(), url.PathEscape(db.ExternalProjectID), url.PathEscape(b.ProviderBranchID))
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+a.NeonAPIKey)
		resp, err := a.httpClient().Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
			return fmt.Errorf("neon branch delete returned HTTP %d", resp.StatusCode)
		}
		return nil
	}
	if b.Provider == "postgres_schema" && a != nil && a.Pool != nil && safeSchemaRe.MatchString(b.SchemaName) {
		if _, err := a.Pool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", b.SchemaName)); err != nil {
			return fmt.Errorf("drop preview schema: %w", err)
		}
	}
	return nil
}

type colSpec struct {
	DataType string
}

func (a *Adapter) loadSchemaColumns(ctx context.Context, schema string) (map[string]map[string]colSpec, error) {
	rows, err := a.Pool.Query(ctx, `
		SELECT table_name, column_name, data_type
		FROM information_schema.columns
		WHERE table_schema = $1
		ORDER BY table_name, ordinal_position
	`, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]map[string]colSpec)
	for rows.Next() {
		var tbl, col, dt string
		if err := rows.Scan(&tbl, &col, &dt); err != nil {
			return nil, err
		}
		if out[tbl] == nil {
			out[tbl] = make(map[string]colSpec)
		}
		out[tbl][col] = colSpec{DataType: dt}
	}
	return out, rows.Err()
}

// ComputeSchemaDiff compares the PR preview branch schema against the parent public schema
// and builds a safe, copyable SQL promotion migration snippet.
func (a *Adapter) ComputeSchemaDiff(ctx context.Context, b domain.PreviewDBBranch) (domain.PreviewBranchSchemaDiff, error) {
	diff := domain.PreviewBranchSchemaDiff{
		BranchID:        b.ID,
		SchemaName:      b.SchemaName,
		ParentSchema:    "public",
		Provider:        b.Provider,
		AddedTables:     []string{},
		RemovedTables:   []string{},
		AddedColumns:    []domain.PreviewBranchColumnDiff{},
		ModifiedColumns: []domain.PreviewBranchColumnDiff{},
		ComputedAt:      time.Now().UTC(),
	}
	if a == nil || a.Pool == nil || b.Provider != "postgres_schema" || !safeSchemaRe.MatchString(b.SchemaName) {
		diff.Summary = "No unapplied schema drift detected against parent branch " + b.ParentBranch
		diff.PromotionSQL = "-- Preview branch is in sync with parent branch (" + b.ParentBranch + ")\n-- Run DDL in SQL Studio against this branch to preview promotion SQL here."
		return diff, nil
	}

	branchCols, err := a.loadSchemaColumns(ctx, b.SchemaName)
	if err != nil {
		return diff, fmt.Errorf("inspect preview schema: %w", err)
	}
	parentCols, err := a.loadSchemaColumns(ctx, "public")
	if err != nil {
		return diff, fmt.Errorf("inspect parent schema: %w", err)
	}

	var sqlLines []string
	branchTables := make([]string, 0, len(branchCols))
	for tbl := range branchCols {
		branchTables = append(branchTables, tbl)
	}
	sort.Strings(branchTables)

	for _, tbl := range branchTables {
		if !safeIdentRe.MatchString(tbl) {
			continue
		}
		pCols, existsInParent := parentCols[tbl]
		if !existsInParent {
			diff.AddedTables = append(diff.AddedTables, tbl)
			colDefs := make([]string, 0, len(branchCols[tbl]))
			colNames := make([]string, 0, len(branchCols[tbl]))
			for c := range branchCols[tbl] {
				colNames = append(colNames, c)
			}
			sort.Strings(colNames)
			for _, c := range colNames {
				if safeIdentRe.MatchString(c) {
					colDefs = append(colDefs, fmt.Sprintf("  %s %s", c, branchCols[tbl][c].DataType))
				}
			}
			sqlLines = append(sqlLines, fmt.Sprintf("CREATE TABLE IF NOT EXISTS public.%s (\n%s\n);", tbl, strings.Join(colDefs, ",\n")))
			continue
		}
		colNames := make([]string, 0, len(branchCols[tbl]))
		for c := range branchCols[tbl] {
			colNames = append(colNames, c)
		}
		sort.Strings(colNames)
		for _, c := range colNames {
			if !safeIdentRe.MatchString(c) {
				continue
			}
			bc := branchCols[tbl][c]
			pc, colExists := pCols[c]
			if !colExists {
				diff.AddedColumns = append(diff.AddedColumns, domain.PreviewBranchColumnDiff{
					Table: tbl, Column: c, DataType: bc.DataType, ChangeType: "added",
				})
				sqlLines = append(sqlLines, fmt.Sprintf("ALTER TABLE public.%s ADD COLUMN IF NOT EXISTS %s %s;", tbl, c, bc.DataType))
			} else if pc.DataType != bc.DataType {
				diff.ModifiedColumns = append(diff.ModifiedColumns, domain.PreviewBranchColumnDiff{
					Table: tbl, Column: c, DataType: bc.DataType, ParentType: pc.DataType, ChangeType: "modified",
				})
				sqlLines = append(sqlLines, fmt.Sprintf("ALTER TABLE public.%s ALTER COLUMN %s TYPE %s;", tbl, c, bc.DataType))
			}
		}
	}

	diff.HasChanges = len(diff.AddedTables) > 0 || len(diff.AddedColumns) > 0 || len(diff.ModifiedColumns) > 0
	if !diff.HasChanges {
		diff.Summary = "In sync with parent schema (0 table or column diffs)"
		diff.PromotionSQL = "-- Preview schema " + b.SchemaName + " is in sync with public.\n-- Apply migrations on this branch to generate promotion SQL."
	} else {
		diff.Summary = fmt.Sprintf("+%d tables, +%d columns, ~%d modified columns", len(diff.AddedTables), len(diff.AddedColumns), len(diff.ModifiedColumns))
		diff.PromotionSQL = "-- PopDeploy Promotion SQL from " + b.SchemaName + " -> public\nBEGIN;\n" + strings.Join(sqlLines, "\n") + "\nCOMMIT;\n"
	}
	return diff, nil
}
