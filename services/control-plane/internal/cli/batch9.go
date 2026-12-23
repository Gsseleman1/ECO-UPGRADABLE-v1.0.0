package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Manifest is the declarative eco.json project manifest (Developer Preview v0.9.0).
type Manifest struct {
	Name           string   `json:"name"`
	Target         string   `json:"target"`
	Region         string   `json:"region"`
	Entry          string   `json:"entry"`
	EnvRequired    []string `json:"env_required"`
	StorageBuckets []string `json:"storage_buckets"`
	Databases      []string `json:"databases"`
}

var manifestNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// DefaultManifest returns the starter manifest used by "popdeploy init".
func DefaultManifest(name, target, region string) Manifest {
	entry := "src/index.ts"
	if target == "pages" {
		entry = "index.html"
	}
	return Manifest{
		Name: name, Target: target, Region: region, Entry: entry,
		EnvRequired: []string{"API_GREETING"}, StorageBuckets: []string{"assets"}, Databases: []string{"primary"},
	}
}

func sanitizeManifestName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == ' ' || r == '.':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "hello-eco-worker"
	}
	if len(out) > 63 {
		out = out[:63]
	}
	return out
}

// cmdInit handles:
//
//	popdeploy init [--name <name>] [--target workers|pages] [--region <region>] [--dir <path>] [--force] [--print] [--json]
//
// It scaffolds eco.json in the target directory (current directory by default).
// --print writes the manifest to stdout without touching the filesystem.
func cmdInit(args []string, env Env) error {
	fs := newFlagSet("init", env)
	name := fs.String("name", "", "project name (default: target directory name)")
	target := fs.String("target", "workers", "workers|pages")
	region := fs.String("region", "global-edge", "primary region (see: popdeploy regions list)")
	dir := fs.String("dir", ".", "directory to scaffold into")
	force := fs.Bool("force", false, "overwrite an existing eco.json")
	printOnly := fs.Bool("print", false, "print the starter eco.json without writing a file")
	asJSON := fs.Bool("json", false, "print a JSON result")
	if err := fs.Parse(args); err != nil {
		return err
	}
	t := strings.ToLower(strings.TrimSpace(*target))
	switch t {
	case "workers", "pages":
	case "cloudflare-workers":
		t = "workers"
	case "cloudflare-pages":
		t = "pages"
	default:
		return errors.New("--target must be workers or pages")
	}
	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return fmt.Errorf("resolve directory: %w", err)
	}
	n := *name
	if strings.TrimSpace(n) == "" {
		n = filepath.Base(absDir)
		if n == string(filepath.Separator) || n == "." {
			n = "hello-eco-worker"
		}
	}
	n = sanitizeManifestName(n)
	if !manifestNameRe.MatchString(n) {
		return fmt.Errorf("invalid project name %q", n)
	}
	regionName := strings.TrimSpace(*region)
	if regionName == "" {
		regionName = "global-edge"
	}
	m := DefaultManifest(n, t, regionName)
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	if *printOnly {
		_, _ = env.Stdout.Write(data)
		return nil
	}
	if st, serr := os.Stat(absDir); serr != nil || !st.IsDir() {
		return fmt.Errorf("directory %s does not exist", absDir)
	}
	path := filepath.Join(absDir, "eco.json")
	if _, serr := os.Stat(path); serr == nil && !*force {
		return fmt.Errorf("%s already exists (use --force to overwrite, or --print to preview)", path)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write eco.json: %w", err)
	}
	if *asJSON {
		printJSON(env.Stdout, map[string]any{"created": path, "manifest": m})
		return nil
	}
	fmt.Fprintf(env.Stdout, "Created %s\n\n", path)
	_, _ = env.Stdout.Write(data)
	fmt.Fprintf(env.Stdout, "\nNext steps:\n")
	fmt.Fprintf(env.Stdout, "  popdeploy login --email you@example.com\n")
	fmt.Fprintf(env.Stdout, "  popdeploy env set --project <projectId> --key API_GREETING --value 'Hello from PopDeploy'\n")
	fmt.Fprintf(env.Stdout, "  popdeploy storage bucket create --project <projectId> --name assets\n")
	fmt.Fprintf(env.Stdout, "  popdeploy db create --project <projectId> --name primary --wait\n")
	fmt.Fprintf(env.Stdout, "  popdeploy deploy --project <projectId> --target %s --wait\n", t)
	return nil
}
