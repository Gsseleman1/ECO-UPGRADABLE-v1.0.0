package builds

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// DetectedFramework describes the framework and build defaults inferred from a repository.
type DetectedFramework struct {
	Framework       string `json:"framework"`
	InstallCommand  string `json:"install_command"`
	BuildCommand    string `json:"build_command"`
	OutputDirectory string `json:"output_directory"`
	EntryFile       string `json:"entry_file"`
	Reason          string `json:"reason"`
}

type packageJSON struct {
	Name            string            `json:"name"`
	Main            string            `json:"main"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func (p packageJSON) hasDep(name string) bool {
	if _, ok := p.Dependencies[name]; ok {
		return true
	}
	if _, ok := p.DevDependencies[name]; ok {
		return true
	}
	return false
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func anyFileExists(dir string, names ...string) string {
	for _, n := range names {
		if fileExists(filepath.Join(dir, n)) {
			return n
		}
	}
	return ""
}

var wranglerMainRe = regexp.MustCompile(`(?m)^s*mains*=s*["']([^"']+)["']`)

func parseWranglerMain(dir string) string {
	for _, name := range []string{"wrangler.toml", "wrangler.jsonc", "wrangler.json"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if strings.HasSuffix(name, ".toml") {
			if m := wranglerMainRe.FindSubmatch(raw); len(m) == 2 {
				return strings.TrimSpace(string(m[1]))
			}
		} else {
			var parsed struct {
				Main string `json:"main"`
			}
			if json.Unmarshal(raw, &parsed) == nil && strings.TrimSpace(parsed.Main) != "" {
				return strings.TrimSpace(parsed.Main)
			}
		}
	}
	return ""
}

// DetectFramework inspects workDir and infers the framework plus sensible build defaults.
// Supported frameworks: nextjs, vite, astro, hono, cloudflare-worker, node-api, static.
func DetectFramework(workDir string) DetectedFramework {
	var pkg packageJSON
	hasPkg := false
	if raw, err := os.ReadFile(filepath.Join(workDir, "package.json")); err == nil {
		if json.Unmarshal(raw, &pkg) == nil {
			hasPkg = true
		}
	}

	hasLockfile := fileExists(filepath.Join(workDir, "package-lock.json"))
	defaultInstall := "npm ci"
	if hasPkg && !hasLockfile {
		defaultInstall = "npm install --no-audit --no-fund"
	}

	// 1. Next.js
	if cfgFile := anyFileExists(workDir, "next.config.js", "next.config.mjs", "next.config.ts", "next.config.cjs"); cfgFile != "" || (hasPkg && pkg.hasDep("next")) {
		reason := "detected next dependency in package.json"
		if cfgFile != "" {
			reason = "detected " + cfgFile
		}
		return DetectedFramework{
			Framework:       "nextjs",
			InstallCommand:  defaultInstall,
			BuildCommand:    "npm run build",
			OutputDirectory: ".next",
			EntryFile:       "",
			Reason:          reason,
		}
	}

	// 2. Astro
	if cfgFile := anyFileExists(workDir, "astro.config.mjs", "astro.config.ts", "astro.config.js", "astro.config.cjs"); cfgFile != "" || (hasPkg && pkg.hasDep("astro")) {
		reason := "detected astro dependency in package.json"
		if cfgFile != "" {
			reason = "detected " + cfgFile
		}
		return DetectedFramework{
			Framework:       "astro",
			InstallCommand:  defaultInstall,
			BuildCommand:    "npm run build",
			OutputDirectory: "dist",
			EntryFile:       "",
			Reason:          reason,
		}
	}

	// 3. Vite
	if cfgFile := anyFileExists(workDir, "vite.config.ts", "vite.config.js", "vite.config.mjs", "vite.config.cjs"); cfgFile != "" || (hasPkg && pkg.hasDep("vite")) {
		reason := "detected vite dependency in package.json"
		if cfgFile != "" {
			reason = "detected " + cfgFile
		}
		return DetectedFramework{
			Framework:       "vite",
			InstallCommand:  defaultInstall,
			BuildCommand:    "npm run build",
			OutputDirectory: "dist",
			EntryFile:       "",
			Reason:          reason,
		}
	}

	// 4. Hono
	if hasPkg && pkg.hasDep("hono") {
		buildCmd := ""
		if _, ok := pkg.Scripts["build"]; ok {
			buildCmd = "npm run build"
		}
		entry := anyFileExists(workDir, "dist/index.js", "src/index.js", "src/index.ts", "index.js")
		if entry == "" {
			entry = "src/index.js"
		}
		return DetectedFramework{
			Framework:       "hono",
			InstallCommand:  defaultInstall,
			BuildCommand:    buildCmd,
			OutputDirectory: "dist",
			EntryFile:       entry,
			Reason:          "detected hono dependency in package.json",
		}
	}

	// 5. Cloudflare Worker (wrangler.toml / wrangler.jsonc / wrangler dep)
	if wFile := anyFileExists(workDir, "wrangler.toml", "wrangler.jsonc", "wrangler.json"); wFile != "" || (hasPkg && (pkg.hasDep("wrangler") || pkg.hasDep("@cloudflare/workers-types"))) {
		installCmd := ""
		buildCmd := ""
		if hasPkg {
			if len(pkg.Dependencies) > 0 || len(pkg.DevDependencies) > 0 {
				installCmd = defaultInstall
			}
			if _, ok := pkg.Scripts["build"]; ok {
				buildCmd = "npm run build"
			}
		}
		entry := parseWranglerMain(workDir)
		if entry == "" {
			entry = anyFileExists(workDir, "dist/index.js", "dist/worker.js", "src/index.js", "src/worker.js", "worker.js", "index.js")
		}
		reason := "detected Cloudflare Worker config"
		if wFile != "" {
			reason = "detected " + wFile
		}
		return DetectedFramework{
			Framework:       "cloudflare-worker",
			InstallCommand:  installCmd,
			BuildCommand:    buildCmd,
			OutputDirectory: "dist",
			EntryFile:       entry,
			Reason:          reason,
		}
	}

	// 6. Node API
	if hasPkg {
		installCmd := ""
		if len(pkg.Dependencies) > 0 || len(pkg.DevDependencies) > 0 {
			installCmd = defaultInstall
		}
		buildCmd := ""
		if _, ok := pkg.Scripts["build"]; ok {
			buildCmd = "npm run build"
		}
		entry := strings.TrimSpace(pkg.Main)
		if entry == "" {
			entry = anyFileExists(workDir, "dist/index.js", "src/index.js", "index.js")
		}
		return DetectedFramework{
			Framework:       "node-api",
			InstallCommand:  installCmd,
			BuildCommand:    buildCmd,
			OutputDirectory: "dist",
			EntryFile:       entry,
			Reason:          "detected package.json",
		}
	}

	// 7. Static HTML / fallback
	reason := "defaulted to static site"
	if fileExists(filepath.Join(workDir, "index.html")) {
		reason = "detected index.html"
	}
	return DetectedFramework{
		Framework:       "static",
		InstallCommand:  "",
		BuildCommand:    "",
		OutputDirectory: ".",
		EntryFile:       "",
		Reason:          reason,
	}
}
