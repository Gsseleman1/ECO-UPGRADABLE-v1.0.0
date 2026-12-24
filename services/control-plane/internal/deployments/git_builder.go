package deployments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	defaultMaxBundleBytes = 5 * 1024 * 1024 // 5 MB cap for Worker bundles
	defaultCloneTimeout   = 60 * time.Second
	defaultBundleTimeout  = 30 * time.Second
)

var (
	// ErrInvalidRepoURL is returned when a repository URL or path fails safety validation.
	ErrInvalidRepoURL = errors.New("invalid repository URL or path")
	// ErrBuildFailed is returned when git clone, entrypoint discovery, or esbuild bundling fails.
	ErrBuildFailed = errors.New("worker build failed")
)

// BuildInput configures a Git-to-Edge Worker build.
type BuildInput struct {
	RepoURL        string
	Branch         string
	RootDir        string
	Entrypoint     string
	EsbuildPath    string
	AllowLocalRepo bool // Only enabled in unit tests for temporary local git repos.
	MaxBundleBytes int64
}

// BuildOutput holds the bundled ES module and metadata produced from a Git repo.
type BuildOutput struct {
	ModuleName    string
	ScriptBytes   []byte
	SizeBytes     int64
	SHA256        string
	CommitSHA     string
	CommitMessage string
	Entrypoint    string
	BundledWith   string // esbuild | direct | starter
	Logs          []string
}

// ValidateRepoURL ensures repoURL is a safe HTTP(S) Git URL (or local file:// in tests)
// and rejects flag injection (leading "-") or control characters.
func ValidateRepoURL(raw string, allowLocal bool) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%w: repository URL is empty", ErrInvalidRepoURL)
	}
	if strings.HasPrefix(s, "-") {
		return "", fmt.Errorf("%w: repository URL cannot start with '-'", ErrInvalidRepoURL)
	}
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: repository URL contains whitespace or control characters", ErrInvalidRepoURL)
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidRepoURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
		if u.Host == "" {
			return "", fmt.Errorf("%w: missing host", ErrInvalidRepoURL)
		}
		return s, nil
	case "http":
		if u.Host == "" {
			return "", fmt.Errorf("%w: missing host", ErrInvalidRepoURL)
		}
		host := strings.ToLower(u.Hostname())
		if !allowLocal && host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return "", fmt.Errorf("%w: only https:// repositories are allowed in production", ErrInvalidRepoURL)
		}
		return s, nil
	case "file":
		if !allowLocal {
			return "", fmt.Errorf("%w: file:// repositories are not allowed", ErrInvalidRepoURL)
		}
		return s, nil
	default:
		return "", fmt.Errorf("%w: unsupported scheme %q (use https://)", ErrInvalidRepoURL, scheme)
	}
}

// SanitizeRelPath validates a relative directory or file path (root_dir / entrypoint),
// preventing absolute paths, NUL bytes, flag injection, and ".." traversal.
func SanitizeRelPath(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.ContainsRune(s, 0) || strings.ContainsRune(s, '\\') {
		return "", fmt.Errorf("%w: invalid characters in path %q", ErrInvalidRepoURL, raw)
	}
	if strings.HasPrefix(s, "/") || filepath.IsAbs(s) {
		return "", fmt.Errorf("%w: path must be relative: %q", ErrInvalidRepoURL, raw)
	}
	if strings.HasPrefix(s, "-") {
		return "", fmt.Errorf("%w: path cannot start with '-': %q", ErrInvalidRepoURL, raw)
	}
	cleaned := filepath.Clean(s)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("%w: path traversal is not allowed: %q", ErrInvalidRepoURL, raw)
	}
	return cleaned, nil
}

// SanitizeBranch validates a git branch name against flag injection and control chars.
func SanitizeBranch(raw string) (string, error) {
	b := strings.TrimSpace(raw)
	if b == "" {
		return "", nil
	}
	if strings.HasPrefix(b, "-") || strings.Contains(b, "..") || strings.ContainsAny(b, " \t\r\n~^:?*[\\") {
		return "", fmt.Errorf("%w: invalid branch name %q", ErrInvalidRepoURL, raw)
	}
	return b, nil
}

var (
	wranglerTomlMainRe = regexp.MustCompile(`(?m)^\s*main\s*=\s*["']([^"']+)["']`)
	jsImportRe         = regexp.MustCompile(`(?m)^\s*(?:import\s+.*?\s+from\s+["']|import\s+["']|export\s+.*?\s+from\s+["']|require\s*\()`)
)

var defaultEntrypointCandidates = []string{
	"src/index.ts",
	"src/index.js",
	"src/worker.ts",
	"src/worker.js",
	"index.ts",
	"index.js",
	"worker.js",
	"src/index.mjs",
	"index.mjs",
}

// DetectEntrypoint locates the Worker entrypoint inside workDir using:
//  1. explicit entrypoint (if set)
//  2. wrangler.toml main = "..."
//  3. wrangler.json / wrangler.jsonc "main": "..."
//  4. standard fallback filenames (src/index.ts, src/index.js, ...)
func DetectEntrypoint(workDir, explicit string) (string, error) {
	absWork, err := filepath.Abs(workDir)
	if err != nil {
		return "", err
	}
	checkFile := func(rel string) (string, bool, error) {
		clean, err := SanitizeRelPath(rel)
		if err != nil {
			return "", false, err
		}
		if clean == "" {
			return "", false, nil
		}
		full := filepath.Join(absWork, clean)
		absFull, err := filepath.Abs(full)
		if err != nil {
			return "", false, err
		}
		if absFull != absWork && !strings.HasPrefix(absFull, absWork+string(filepath.Separator)) {
			return "", false, fmt.Errorf("%w: entrypoint escapes work directory", ErrInvalidRepoURL)
		}
		st, err := os.Stat(absFull)
		if err == nil && !st.IsDir() {
			return clean, true, nil
		}
		return "", false, nil
	}

	if strings.TrimSpace(explicit) != "" {
		rel, ok, err := checkFile(explicit)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("%w: configured entrypoint %q not found", ErrBuildFailed, explicit)
		}
		return rel, nil
	}

	// 1. wrangler.toml
	if raw, err := os.ReadFile(filepath.Join(absWork, "wrangler.toml")); err == nil {
		// Strip inline comments line by line so commented-out main lines are ignored.
		var active []string
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			active = append(active, line)
		}
		if m := wranglerTomlMainRe.FindStringSubmatch(strings.Join(active, "\n")); len(m) == 2 {
			if rel, ok, err := checkFile(m[1]); err != nil {
				return "", err
			} else if ok {
				return rel, nil
			}
		}
	}

	// 2. wrangler.json / wrangler.jsonc
	for _, cfgName := range []string{"wrangler.json", "wrangler.jsonc"} {
		if raw, err := os.ReadFile(filepath.Join(absWork, cfgName)); err == nil {
			cleaned := stripJSONCComments(string(raw))
			var parsed struct {
				Main string `json:"main"`
			}
			if json.Unmarshal([]byte(cleaned), &parsed) == nil && strings.TrimSpace(parsed.Main) != "" {
				if rel, ok, err := checkFile(parsed.Main); err != nil {
					return "", err
				} else if ok {
					return rel, nil
				}
			}
		}
	}

	// 3. Fallback candidates
	for _, cand := range defaultEntrypointCandidates {
		if rel, ok, err := checkFile(cand); err == nil && ok {
			return rel, nil
		}
	}

	return "", fmt.Errorf("%w: could not locate Worker entrypoint (checked wrangler.toml, wrangler.jsonc, src/index.ts, src/index.js, index.ts, index.js)", ErrBuildFailed)
}

func stripJSONCComments(src string) string {
	var out strings.Builder
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}

// BuildWorkerFromGit clones a Git repository into a temporary directory, detects the Worker
// entrypoint, bundles it with esbuild (or loads plain JS directly as fallback), and cleans up.
func BuildWorkerFromGit(ctx context.Context, in BuildInput) (BuildOutput, error) {
	repoURL, err := ValidateRepoURL(in.RepoURL, in.AllowLocalRepo)
	if err != nil {
		return BuildOutput{}, err
	}
	branch, err := SanitizeBranch(in.Branch)
	if err != nil {
		return BuildOutput{}, err
	}
	rootDir, err := SanitizeRelPath(in.RootDir)
	if err != nil {
		return BuildOutput{}, err
	}
	entrypointExplicit, err := SanitizeRelPath(in.Entrypoint)
	if err != nil {
		return BuildOutput{}, err
	}
	maxBytes := in.MaxBundleBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxBundleBytes
	}

	tmpDir, err := os.MkdirTemp("", "popdeploy-build-*")
	if err != nil {
		return BuildOutput{}, fmt.Errorf("%w: failed to create build temp dir: %v", ErrBuildFailed, err)
	}
	defer os.RemoveAll(tmpDir)

	cloneDir := filepath.Join(tmpDir, "repo")
	cloneCtx, cancelClone := context.WithTimeout(ctx, defaultCloneTimeout)
	defer cancelClone()

	gitArgs := []string{"clone", "--depth", "1", "--single-branch"}
	if branch != "" {
		gitArgs = append(gitArgs, "--branch", branch)
	}
	gitArgs = append(gitArgs, "--", repoURL, cloneDir)

	cloneCmd := exec.CommandContext(cloneCtx, "git", gitArgs...)
	cloneCmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var cloneOut bytes.Buffer
	cloneCmd.Stdout = &cloneOut
	cloneCmd.Stderr = &cloneOut
	if err := cloneCmd.Run(); err != nil {
		detail := strings.TrimSpace(cloneOut.String())
		if len(detail) > 400 {
			detail = detail[:400]
		}
		return BuildOutput{}, fmt.Errorf("%w: git clone failed: %s (%v)", ErrBuildFailed, detail, err)
	}

	commitSHA := runGitMeta(ctx, cloneDir, "rev-parse", "--short", "HEAD")
	commitMsg := runGitMeta(ctx, cloneDir, "log", "-1", "--pretty=%s")

	logs := []string{}
	branchLabel := branch
	if branchLabel == "" {
		branchLabel = "default"
	}
	logs = append(logs, fmt.Sprintf("[clone] Cloned %s (%s) @ %s", repoURL, branchLabel, commitSHA))

	workDir := cloneDir
	if rootDir != "" {
		workDir = filepath.Join(cloneDir, rootDir)
		absClone, _ := filepath.Abs(cloneDir)
		absWork, _ := filepath.Abs(workDir)
		if !strings.HasPrefix(absWork, absClone+string(filepath.Separator)) {
			return BuildOutput{}, fmt.Errorf("%w: root_dir escapes repository", ErrInvalidRepoURL)
		}
		st, err := os.Stat(workDir)
		if err != nil || !st.IsDir() {
			return BuildOutput{}, fmt.Errorf("%w: root_dir %q not found in repository", ErrBuildFailed, rootDir)
		}
		logs = append(logs, fmt.Sprintf("[clone] Using root directory %s", rootDir))
	}

	entryRel, err := DetectEntrypoint(workDir, entrypointExplicit)
	if err != nil {
		return BuildOutput{}, err
	}

	scriptBytes, bundledWith, err := bundleWorker(ctx, workDir, entryRel, tmpDir, in.EsbuildPath, maxBytes)
	if err != nil {
		return BuildOutput{}, err
	}

	kb := float64(len(scriptBytes)) / 1024.0
	if bundledWith == "esbuild" {
		logs = append(logs, fmt.Sprintf("[bundle] Bundled %s (%.1f KB) via esbuild", entryRel, kb))
	} else {
		logs = append(logs, fmt.Sprintf("[bundle] Loaded %s (%.1f KB) directly (plain ES module)", entryRel, kb))
	}

	sum := sha256.Sum256(scriptBytes)
	return BuildOutput{
		ModuleName:    "worker.mjs",
		ScriptBytes:   scriptBytes,
		SizeBytes:     int64(len(scriptBytes)),
		SHA256:        hex.EncodeToString(sum[:]),
		CommitSHA:     commitSHA,
		CommitMessage: commitMsg,
		Entrypoint:    entryRel,
		BundledWith:   bundledWith,
		Logs:          logs,
	}, nil
}

func runGitMeta(ctx context.Context, dir string, args ...string) string {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	fullArgs := append([]string{"-C", dir}, args...)
	out, err := exec.CommandContext(cctx, "git", fullArgs...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func resolveEsbuildPath(explicit string) string {
	if p := strings.TrimSpace(explicit); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		if lp, err := exec.LookPath(p); err == nil {
			return lp
		}
	}
	if p := strings.TrimSpace(os.Getenv("ECO_ESBUILD_PATH")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		if lp, err := exec.LookPath(p); err == nil {
			return lp
		}
	}
	if lp, err := exec.LookPath("esbuild"); err == nil {
		return lp
	}
	return ""
}

func bundleWorker(ctx context.Context, workDir, entryRel, tmpDir, esbuildOverride string, maxBytes int64) ([]byte, string, error) {
	esbuildBin := resolveEsbuildPath(esbuildOverride)
	if esbuildBin != "" {
		outFile := filepath.Join(tmpDir, "worker.mjs")
		bctx, cancel := context.WithTimeout(ctx, defaultBundleTimeout)
		defer cancel()
		cmd := exec.CommandContext(bctx, esbuildBin,
			entryRel,
			"--bundle",
			"--format=esm",
			"--target=es2022",
			"--platform=browser",
			"--outfile="+outFile,
		)
		cmd.Dir = workDir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			detail := strings.TrimSpace(stderr.String())
			if len(detail) > 500 {
				detail = detail[:500]
			}
			return nil, "", fmt.Errorf("%w: esbuild failed: %s (%v)", ErrBuildFailed, detail, err)
		}
		raw, err := os.ReadFile(outFile)
		if err != nil {
			return nil, "", fmt.Errorf("%w: failed reading bundled worker: %v", ErrBuildFailed, err)
		}
		if int64(len(raw)) > maxBytes {
			return nil, "", fmt.Errorf("%w: bundled worker size %d bytes exceeds limit of %d bytes", ErrBuildFailed, len(raw), maxBytes)
		}
		return raw, "esbuild", nil
	}

	// Fallback when esbuild is not installed: allow single-file plain JS/MJS with no imports.
	ext := strings.ToLower(filepath.Ext(entryRel))
	if ext != ".js" && ext != ".mjs" {
		return nil, "", fmt.Errorf("%w: esbuild is required to bundle %q (install esbuild or set ECO_ESBUILD_PATH)", ErrBuildFailed, entryRel)
	}
	raw, err := os.ReadFile(filepath.Join(workDir, entryRel))
	if err != nil {
		return nil, "", fmt.Errorf("%w: failed reading entrypoint %q: %v", ErrBuildFailed, entryRel, err)
	}
	if int64(len(raw)) > maxBytes {
		return nil, "", fmt.Errorf("%w: worker file size %d bytes exceeds limit of %d bytes", ErrBuildFailed, len(raw), maxBytes)
	}
	if jsImportRe.Match(raw) {
		return nil, "", fmt.Errorf("%w: esbuild is required to bundle %q because it contains imports", ErrBuildFailed, entryRel)
	}
	return raw, "direct", nil
}

// DefaultStarterWorkerScript generates a clean, self-contained ES module Cloudflare Worker
// used when triggering a live deployment without a Git repository URL.
func DefaultStarterWorkerScript(projectSlug, env, branch, commitSHA string) []byte {
	meta, _ := json.Marshal(map[string]string{
		"platform":    "PopDeploy",
		"project":     projectSlug,
		"environment": env,
		"branch":      branch,
		"commit_sha":  commitSHA,
	})
	script := fmt.Sprintf(`const META = %s;

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const colo = (request.cf && request.cf.colo) || "global-edge";
    const payload = {
      ok: true,
      ...META,
      path: url.pathname,
      region: env.ECO_REGION || colo,
      message: env.API_GREETING || "Deployed live to Cloudflare Edge via PopDeploy!",
      timestamp: new Date().toISOString(),
    };
    if (url.pathname === "/health") {
      return new Response(JSON.stringify({ status: "ok", ...META, region: payload.region }, null, 2) + "\n", {
        status: 200,
        headers: { "content-type": "application/json; charset=utf-8", "x-powered-by": "PopDeploy" },
      });
    }
    return new Response(JSON.stringify(payload, null, 2) + "\n", {
      status: 200,
      headers: { "content-type": "application/json; charset=utf-8", "x-powered-by": "PopDeploy" },
    });
  },
};
`, string(meta))
	return []byte(script)
}
