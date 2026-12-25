package previewbranches

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Service orchestrates Full-Stack PR Preview Branches (Edge Preview URL + Isolated Postgres DB Branch).
type Service struct {
	Store            store.Store
	Adapter          *Adapter
	Cipher           envvars.Cipher
	Obs              *observability.Hub
	WorkersSubdomain string
}

// CreateInput holds parameters for provisioning a PR preview database branch.
type CreateInput struct {
	Project           domain.Project
	DatabaseID        string
	PRNumber          int
	GitBranch         string
	ParentBranch      string
	PreviewURL        string
	AutoDeleteOnClose bool
	ActorID           string
}

func (s *Service) adapter() *Adapter {
	if s.Adapter != nil {
		if s.Adapter.Pool == nil {
			if pp, ok := s.Store.(PoolProvider); ok {
				s.Adapter.Pool = pp.Pool()
			}
		}
		return s.Adapter
	}
	a := &Adapter{}
	if pp, ok := s.Store.(PoolProvider); ok {
		a.Pool = pp.Pool()
	}
	return a
}

func (s *Service) defaultPreviewURL(projectSlug string, prNumber int) string {
	sub := strings.TrimSpace(s.WorkersSubdomain)
	if sub == "" {
		sub = "workers.dev"
	}
	slug := strings.TrimSpace(projectSlug)
	if slug == "" {
		slug = "app"
	}
	return fmt.Sprintf("https://pr-%d-%s.%s", prNumber, slug, sub)
}

func (s *Service) resolveDatabase(ctx context.Context, projectID, databaseID string) *domain.DatabaseInstance {
	dbs, err := s.Store.ListDatabases(ctx, projectID)
	if err != nil || len(dbs) == 0 {
		return nil
	}
	if strings.TrimSpace(databaseID) != "" {
		for i := range dbs {
			if dbs[i].ID == databaseID {
				return &dbs[i]
			}
		}
	}
	return &dbs[0]
}

// EnsureForPR idempotently returns an active preview DB branch for (project, prNumber) or provisions one.
func (s *Service) EnsureForPR(ctx context.Context, in CreateInput) (domain.PreviewDBBranch, bool, error) {
	if in.PRNumber <= 0 {
		return domain.PreviewDBBranch{}, false, errors.New("pr_number must be > 0")
	}
	existing, err := s.Store.ListPreviewDBBranches(ctx, in.Project.ID)
	if err == nil {
		for _, b := range existing {
			if b.PRNumber == in.PRNumber && (b.Status == "ready" || b.Status == "provisioning") {
				return b, false, nil
			}
		}
	}
	created, err := s.Create(ctx, in)
	return created, true, err
}

// Create provisions a new isolated preview database branch and injects DATABASE_URL into preview env vars.
func (s *Service) Create(ctx context.Context, in CreateInput) (domain.PreviewDBBranch, error) {
	if in.PRNumber <= 0 {
		return domain.PreviewDBBranch{}, errors.New("pr_number must be > 0")
	}
	gitBranch := strings.TrimSpace(in.GitBranch)
	if gitBranch == "" {
		gitBranch = fmt.Sprintf("pr-%d", in.PRNumber)
	}
	parentBranch := strings.TrimSpace(in.ParentBranch)
	if parentBranch == "" {
		parentBranch = "main"
	}
	previewURL := strings.TrimSpace(in.PreviewURL)
	if previewURL == "" {
		previewURL = s.defaultPreviewURL(in.Project.Slug, in.PRNumber)
	}

	db := s.resolveDatabase(ctx, in.Project.ID, in.DatabaseID)
	dbID := strings.TrimSpace(in.DatabaseID)
	if db != nil {
		dbID = db.ID
	}

	branchName := fmt.Sprintf("pr-%d-%s", in.PRNumber, sanitizeBranchSegment(gitBranch))
	prov, err := s.adapter().CreateBranch(ctx, db, in.PRNumber, branchName)
	if err != nil {
		return domain.PreviewDBBranch{}, err
	}

	branch, err := s.Store.CreatePreviewDBBranch(ctx, domain.PreviewDBBranch{
		ProjectID:           in.Project.ID,
		DatabaseID:          dbID,
		PRNumber:            in.PRNumber,
		GitBranch:           gitBranch,
		BranchName:          branchName,
		Provider:            prov.Provider,
		ProviderBranchID:    prov.ProviderBranchID,
		ParentBranch:        parentBranch,
		Status:              "ready",
		PreviewURL:          previewURL,
		ConnectionURIMasked: prov.ConnectionURIMasked,
		SchemaName:          prov.SchemaName,
		AutoDeleteOnClose:   in.AutoDeleteOnClose,
		LastDiffSummaryJSON: `{"summary":"In sync with parent branch","has_changes":false}`,
	})
	if err != nil {
		return domain.PreviewDBBranch{}, err
	}

	_, _ = s.Store.AppendPreviewBranchEvent(ctx, domain.PreviewBranchEvent{
		BranchID:  branch.ID,
		ProjectID: in.Project.ID,
		EventType: "created",
		Message:   fmt.Sprintf("Provisioned isolated %s branch %s for PR #%d (%s)", branch.Provider, branch.BranchName, branch.PRNumber, branch.GitBranch),
	})

	// Auto-inject DATABASE_URL into preview environment variables when encryption cipher is available.
	envKey := fmt.Sprintf("PR_%d_DATABASE_URL", branch.PRNumber)
	if s.Cipher != nil && prov.ConnectionURI != "" {
		if enc, encErr := s.Cipher.Encrypt(prov.ConnectionURI); encErr == nil {
			if existing, findErr := s.Store.FindEnvVar(ctx, in.Project.ID, "preview", envKey); findErr == nil {
				existing.EncryptedValue = enc
				existing.UpdatedBy = in.ActorID
				_, _ = s.Store.UpdateEnvVar(ctx, existing)
			} else {
				_, _ = s.Store.CreateEnvVar(ctx, domain.EnvVar{
					ProjectID:      in.Project.ID,
					Key:            envKey,
					EncryptedValue: enc,
					KeyVersion:     "v1",
					Environment:    "preview",
					IsSecret:       true,
					Description:    fmt.Sprintf("Auto-injected isolated Postgres branch URI for PR #%d", branch.PRNumber),
					CreatedBy:      in.ActorID,
					UpdatedBy:      in.ActorID,
				})
			}
		}
	}
	_, _ = s.Store.AppendPreviewBranchEvent(ctx, domain.PreviewBranchEvent{
		BranchID:  branch.ID,
		ProjectID: in.Project.ID,
		EventType: "env_injected",
		Message:   fmt.Sprintf("Auto-injected DATABASE_URL (%s) into preview environment for %s", envKey, branch.PreviewURL),
	})

	_ = s.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID:        in.Project.OrgID,
		ProjectID:    in.Project.ID,
		ActorID:      in.ActorID,
		Action:       "preview_branch.created",
		ResourceType: "preview_db_branch",
		ResourceID:   branch.ID,
		Metadata: map[string]any{
			"pr_number":  branch.PRNumber,
			"git_branch": branch.GitBranch,
			"provider":   branch.Provider,
		},
	})
	return branch, nil
}

// Diff computes a live schema diff between the preview DB branch and its parent schema.
func (s *Service) Diff(ctx context.Context, projectID, branchID string) (domain.PreviewBranchSchemaDiff, error) {
	b, err := s.Store.GetPreviewDBBranch(ctx, projectID, branchID)
	if err != nil {
		return domain.PreviewBranchSchemaDiff{}, err
	}
	diff, err := s.adapter().ComputeSchemaDiff(ctx, b)
	if err != nil {
		return domain.PreviewBranchSchemaDiff{}, err
	}
	summaryBytes, _ := json.Marshal(map[string]any{
		"summary":          diff.Summary,
		"has_changes":      diff.HasChanges,
		"added_tables":     len(diff.AddedTables),
		"added_columns":    len(diff.AddedColumns),
		"modified_columns": len(diff.ModifiedColumns),
		"computed_at":      diff.ComputedAt,
	})
	b.LastDiffSummaryJSON = string(summaryBytes)
	_, _ = s.Store.UpdatePreviewDBBranch(ctx, b)
	_, _ = s.Store.AppendPreviewBranchEvent(ctx, domain.PreviewBranchEvent{
		BranchID:  b.ID,
		ProjectID: projectID,
		EventType: "schema_diffed",
		Message:   "Computed schema diff: " + diff.Summary,
	})
	return diff, nil
}

// Reseed resets the isolated preview DB branch from its parent branch.
func (s *Service) Reseed(ctx context.Context, projectID, branchID string) (domain.PreviewDBBranch, error) {
	b, err := s.Store.GetPreviewDBBranch(ctx, projectID, branchID)
	if err != nil {
		return domain.PreviewDBBranch{}, err
	}
	if b.Status == "destroyed" {
		return domain.PreviewDBBranch{}, errors.New("cannot reseed a destroyed preview branch")
	}
	db := s.resolveDatabase(ctx, projectID, b.DatabaseID)
	if err := s.adapter().ReseedBranch(ctx, db, b); err != nil {
		return domain.PreviewDBBranch{}, err
	}
	b.Status = "ready"
	b.LastDiffSummaryJSON = `{"summary":"Reseeded from parent branch","has_changes":false}`
	updated, err := s.Store.UpdatePreviewDBBranch(ctx, b)
	if err != nil {
		return domain.PreviewDBBranch{}, err
	}
	_, _ = s.Store.AppendPreviewBranchEvent(ctx, domain.PreviewBranchEvent{
		BranchID:  b.ID,
		ProjectID: projectID,
		EventType: "reseeded",
		Message:   fmt.Sprintf("Reseeded preview branch %s cleanly from %s", b.BranchName, b.ParentBranch),
	})
	return updated, nil
}

// Destroy tears down a specific preview DB branch.
func (s *Service) Destroy(ctx context.Context, projectID, branchID, reason string) (domain.PreviewDBBranch, error) {
	b, err := s.Store.GetPreviewDBBranch(ctx, projectID, branchID)
	if err != nil {
		return domain.PreviewDBBranch{}, err
	}
	db := s.resolveDatabase(ctx, projectID, b.DatabaseID)
	if err := s.adapter().DestroyBranch(ctx, db, b); err != nil {
		return domain.PreviewDBBranch{}, err
	}
	now := time.Now().UTC()
	b.Status = "destroyed"
	b.DestroyedAt = &now
	updated, err := s.Store.UpdatePreviewDBBranch(ctx, b)
	if err != nil {
		return domain.PreviewDBBranch{}, err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Destroyed manually from PopDeploy Console"
	}
	_, _ = s.Store.AppendPreviewBranchEvent(ctx, domain.PreviewBranchEvent{
		BranchID:  b.ID,
		ProjectID: projectID,
		EventType: "destroyed",
		Message:   reason,
	})
	return updated, nil
}

// TeardownForPR automatically destroys all active auto-delete preview DB branches when a GitHub PR closes or merges.
func (s *Service) TeardownForPR(ctx context.Context, projectID string, prNumber int, merged bool) (int, error) {
	if prNumber <= 0 {
		return 0, nil
	}
	branches, err := s.Store.ListPreviewDBBranches(ctx, projectID)
	if err != nil {
		return 0, err
	}
	count := 0
	reason := fmt.Sprintf("Auto-destroyed after GitHub PR #%d closed", prNumber)
	if merged {
		reason = fmt.Sprintf("Auto-destroyed after GitHub PR #%d merged", prNumber)
	}
	for _, b := range branches {
		if b.PRNumber == prNumber && b.AutoDeleteOnClose && b.Status != "destroyed" {
			if _, err := s.Destroy(ctx, projectID, b.ID, reason); err == nil {
				count++
			}
		}
	}
	return count, nil
}

func sanitizeBranchSegment(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == '-' || r == '_' || r == '/' {
			b.WriteRune('-')
		}
		if b.Len() >= 24 {
			break
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "preview"
	}
	return res
}

// EnsureForPRBuild satisfies builds.PreviewBranchEnsurer for automatic PR build DB branch provisioning.
func (s *Service) EnsureForPRBuild(ctx context.Context, project domain.Project, prNumber int, gitBranch string) (domain.PreviewDBBranch, bool, error) {
	return s.EnsureForPR(ctx, CreateInput{
		Project:           project,
		PRNumber:          prNumber,
		GitBranch:         gitBranch,
		AutoDeleteOnClose: true,
		ActorID:           "system:build-runner",
	})
}
