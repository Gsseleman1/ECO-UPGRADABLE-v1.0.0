package deployments

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestBatch6StubDeployAdapterDeterministic(t *testing.T) {
	a := NewDeployAdapter("", "", "")
	if a.Mode() != "stub" {
		t.Fatalf("default mode = %s", a.Mode())
	}
	req := DeployRequest{ProjectID: "prj_edge_01", ProjectSlug: "edge-api", DeploymentID: "dep_1", Target: "cloudflare-pages", Environment: "preview", Branch: "feature/x", CommitSHA: "abc1234"}
	r1, err := a.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	r2, _ := a.Deploy(context.Background(), req)
	if r1.ExternalID != r2.ExternalID || !strings.HasPrefix(r1.ExternalID, "cfp_") {
		t.Fatalf("stub ids not deterministic: %s vs %s", r1.ExternalID, r2.ExternalID)
	}
	if r1.URL != "https://feature-x.edge-api.pages.dev" || len(r1.EdgeRegions) == 0 || r1.Bundle.SizeBytes == 0 {
		t.Fatalf("unexpected stub result: %+v", r1)
	}
	st, err := a.GetDeploymentStatus(context.Background(), r1.ExternalID)
	if err != nil || st.Status != "success" {
		t.Fatalf("status: %+v %v", st, err)
	}
	rb, err := a.Rollback(context.Background(), RollbackRequest{DeploymentID: "dep_1", Target: "cloudflare-pages", ExternalID: r1.ExternalID})
	if err != nil || rb.Status != "rolled_back" {
		t.Fatalf("rollback: %+v %v", rb, err)
	}
	w, _ := a.Deploy(context.Background(), DeployRequest{ProjectSlug: "edge-api", DeploymentID: "dep_2", Target: "cloudflare-workers", Environment: "production", Branch: "main"})
	if !strings.HasPrefix(w.ExternalID, "cfw_") || w.URL != "https://edge-api.eco.workers.dev" {
		t.Fatalf("workers stub: %+v", w)
	}
}

func TestBatch6LiveDeployAdapterCredentialsAndRequests(t *testing.T) {
	live := NewDeployAdapter("live", "", "")
	if live.Mode() != "live" {
		t.Fatal("expected live mode")
	}
	if _, err := live.Deploy(context.Background(), DeployRequest{Target: "cloudflare-workers"}); !errors.Is(err, ErrDeployCredentialsMissing) {
		t.Fatalf("expected credentials error, got %v", err)
	}
	if _, err := live.Rollback(context.Background(), RollbackRequest{}); !errors.Is(err, ErrDeployCredentialsMissing) {
		t.Fatalf("expected credentials error on rollback, got %v", err)
	}
	l := NewLiveCloudflareDeployAdapter("acct123", "token123")
	req, err := l.BuildDeployRequest(context.Background(), DeployRequest{ProjectSlug: "edge-api", Target: "cloudflare-workers"})
	if err != nil || req.URL.String() != "https://api.cloudflare.com/client/v4/accounts/acct123/workers/scripts/edge-api" || req.Method != "PUT" {
		t.Fatalf("workers request: %v %v", req, err)
	}
	req, err = l.BuildDeployRequest(context.Background(), DeployRequest{ProjectSlug: "site", Target: "cloudflare-pages", Branch: "main"})
	if err != nil || req.URL.String() != "https://api.cloudflare.com/client/v4/accounts/acct123/pages/projects/site/deployments" || req.Method != "POST" {
		t.Fatalf("pages request: %v %v", req, err)
	}
	if req.Header.Get("Authorization") != "Bearer token123" {
		t.Fatal("missing bearer token")
	}
}
