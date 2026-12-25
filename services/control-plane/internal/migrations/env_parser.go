package migrations

import (
	"regexp"
	"strings"
)

var validEnvKeyRe = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

const maxEnvValueBytes = 64 * 1024

// RemapHint provides actionable migration guidance for Vercel / Supabase keys.
type RemapHint struct {
	Key        string `json:"key"`
	Category   string `json:"category"` // supabase_db | supabase_auth | supabase_storage | vercel_runtime
	Severity   string `json:"severity"` // replace | remap | info
	Advice     string `json:"advice"`
	TargetHint string `json:"target_hint,omitempty"`
}

// ParsedEnvItem is a single parsed variable from a .env payload.
// Plaintext values are NEVER returned to HTTP callers; only masked metadata is serialized.
type ParsedEnvItem struct {
	LineNumber      int        `json:"line_number"`
	Key             string     `json:"key"`
	Value           string     `json:"-"` // never serialized!
	MaskedValue     string     `json:"masked_value"`
	ValueLength     int        `json:"value_length"`
	SuggestedSecret bool       `json:"suggested_secret"`
	RemapHint       *RemapHint `json:"remap_hint,omitempty"`
}

// SkippedEnvLine records a malformed or oversized line encountered during .env parsing.
type SkippedEnvLine struct {
	LineNumber int    `json:"line_number"`
	Reason     string `json:"reason"`
	Preview    string `json:"preview"`
}

// ParseEnvResult holds the full analysis of a pasted .env / `vercel env pull` file.
type ParseEnvResult struct {
	Items      []ParsedEnvItem  `json:"items"`
	Skipped    []SkippedEnvLine `json:"skipped"`
	RemapHints []RemapHint      `json:"remap_hints"`
	Duplicates []string         `json:"duplicates,omitempty"`
}

// ParseDotEnv parses standard .env and `vercel env pull` files:
//   - Blank lines & full-line # comments are ignored
//   - Optional leading `export ` prefix
//   - Single-quoted ('...') literal values
//   - Double-quoted ("...") values with \n, \r, \t, \", \\ escapes
//   - Unquoted values with inline # comments stripped when preceded by whitespace
//   - Key name validation (^[A-Za-z_][A-Za-z0-9_]*$, <= 128 chars) and 64 KiB value limit
//   - Duplicate keys keep the last occurrence and record the duplicate key name
func ParseDotEnv(raw string) ParseEnvResult {
	res := ParseEnvResult{
		Items:      []ParsedEnvItem{},
		Skipped:    []SkippedEnvLine{},
		RemapHints: []RemapHint{},
	}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")

	seenIdx := map[string]int{}
	dupSeen := map[string]bool{}

	for i, line := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "export ") || strings.HasPrefix(trimmed, "export\t") {
			trimmed = strings.TrimSpace(trimmed[len("export"):])
		}
		eqIdx := strings.IndexByte(trimmed, '=')
		if eqIdx <= 0 {
			res.Skipped = append(res.Skipped, SkippedEnvLine{
				LineNumber: lineNo,
				Reason:     "missing '=' assignment",
				Preview:    safeLinePreview(trimmed),
			})
			continue
		}
		key := strings.TrimSpace(trimmed[:eqIdx])
		if !validEnvKeyRe.MatchString(key) || len(key) > 128 {
			res.Skipped = append(res.Skipped, SkippedEnvLine{
				LineNumber: lineNo,
				Reason:     "invalid key name (must match ^[A-Za-z_][A-Za-z0-9_]*$ and <= 128 chars)",
				Preview:    safeLinePreview(key),
			})
			continue
		}
		valPart := strings.TrimSpace(trimmed[eqIdx+1:])
		val, errMsg := parseEnvValue(valPart)
		if errMsg != "" {
			res.Skipped = append(res.Skipped, SkippedEnvLine{
				LineNumber: lineNo,
				Reason:     errMsg,
				Preview:    key + "=...",
			})
			continue
		}
		if len(val) > maxEnvValueBytes {
			res.Skipped = append(res.Skipped, SkippedEnvLine{
				LineNumber: lineNo,
				Reason:     "value exceeds 64 KiB limit",
				Preview:    key + "=...",
			})
			continue
		}

		hint := AnalyzeMigrationKey(key)
		item := ParsedEnvItem{
			LineNumber:      lineNo,
			Key:             key,
			Value:           val,
			MaskedValue:     maskEnvPreview(val),
			ValueLength:     len(val),
			SuggestedSecret: isLikelySecretKey(key),
			RemapHint:       hint,
		}
		if prevIdx, exists := seenIdx[key]; exists {
			res.Items[prevIdx] = item
			if !dupSeen[key] {
				dupSeen[key] = true
				res.Duplicates = append(res.Duplicates, key)
			}
		} else {
			seenIdx[key] = len(res.Items)
			res.Items = append(res.Items, item)
		}
	}

	// Collect unique remap hints from final deduplicated items
	for _, it := range res.Items {
		if it.RemapHint != nil {
			res.RemapHints = append(res.RemapHints, *it.RemapHint)
		}
	}
	return res
}

func parseEnvValue(raw string) (string, string) {
	if raw == "" {
		return "", ""
	}
	if raw[0] == '\'' {
		end := strings.IndexByte(raw[1:], '\'')
		if end < 0 {
			return "", "unterminated single-quoted value"
		}
		return raw[1 : 1+end], ""
	}
	if raw[0] == '"' {
		var b strings.Builder
		escaped := false
		for i := 1; i < len(raw); i++ {
			ch := raw[i]
			if escaped {
				switch ch {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				case '"':
					b.WriteByte('"')
				case '\\':
					b.WriteByte('\\')
				default:
					b.WriteByte('\\')
					b.WriteByte(ch)
				}
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				return b.String(), ""
			}
			b.WriteByte(ch)
		}
		return "", "unterminated double-quoted value"
	}
	// Unquoted value: strip inline # comment preceded by whitespace
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && i > 0 && (raw[i-1] == ' ' || raw[i-1] == '\t') {
			return strings.TrimSpace(raw[:i]), ""
		}
	}
	return strings.TrimSpace(raw), ""
}

func maskEnvPreview(v string) string {
	if v == "" {
		return "(empty)"
	}
	if len(v) <= 4 {
		return "••••••••"
	}
	return v[:2] + "••••••" + v[len(v)-2:]
}

func safeLinePreview(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}

func isLikelySecretKey(key string) bool {
	u := strings.ToUpper(key)
	if strings.HasPrefix(u, "NEXT_PUBLIC_") && !strings.Contains(u, "SECRET") && !strings.Contains(u, "KEY") {
		return false
	}
	switch u {
	case "NODE_ENV", "PORT", "APP_ENV", "VERCEL_ENV", "VERCEL_URL", "VERCEL_REGION", "LOG_LEVEL":
		return false
	}
	secretTokens := []string{"SECRET", "KEY", "TOKEN", "PASSWORD", "PASSWD", "DATABASE_URL", "POSTGRES", "DIRECT_URL", "PRIVATE", "DSN", "CREDENTIAL", "AUTH", "JWT", "WEBHOOK"}
	for _, tok := range secretTokens {
		if strings.Contains(u, tok) {
			return true
		}
	}
	return true
}

// AnalyzeMigrationKey flags Vercel and Supabase keys with clear PopDeploy remapping advice.
func AnalyzeMigrationKey(key string) *RemapHint {
	u := strings.ToUpper(strings.TrimSpace(key))
	switch u {
	case "DATABASE_URL", "DIRECT_URL", "SUPABASE_DB_URL", "POSTGRES_URL", "POSTGRES_PRISMA_URL", "POSTGRES_URL_NON_POOLING":
		return &RemapHint{
			Key:        key,
			Category:   "supabase_db",
			Severity:   "replace",
			Advice:     "Replace with your PopDeploy Postgres 17 connection URI after provisioning & verifying Step 2.",
			TargetHint: "PopDeploy Databases -> Connection URI",
		}
	case "POSTGRES_HOST", "POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DATABASE":
		return &RemapHint{
			Key:        key,
			Category:   "supabase_db",
			Severity:   "replace",
			Advice:     "Update discrete Postgres credentials to match your PopDeploy Postgres 17 instance from Step 2.",
			TargetHint: "PopDeploy Databases",
		}
	case "NEXT_PUBLIC_SUPABASE_URL", "SUPABASE_URL":
		return &RemapHint{
			Key:        key,
			Category:   "supabase_auth",
			Severity:   "remap",
			Advice:     "Point API/Auth calls to your PopDeploy API base URL and R2 public bucket domain.",
			TargetHint: "PopDeploy API / R2 Bucket",
		}
	case "SUPABASE_SERVICE_ROLE_KEY", "SUPABASE_ANON_KEY", "NEXT_PUBLIC_SUPABASE_ANON_KEY", "SUPABASE_JWT_SECRET":
		return &RemapHint{
			Key:        key,
			Category:   "supabase_auth",
			Severity:   "remap",
			Advice:     "Rotate/replace with PopDeploy Identity PAT or JWT secret; do not keep Supabase service keys active after cutover.",
			TargetHint: "Identity & Access -> Personal Access Tokens",
		}
	case "VERCEL_URL", "VERCEL_PROJECT_PRODUCTION_URL":
		return &RemapHint{
			Key:        key,
			Category:   "vercel_runtime",
			Severity:   "remap",
			Advice:     "Replace with your PopDeploy *.popdeployhq.workers.dev preview URL or Custom Domain from Step 4.",
			TargetHint: "Domains / Deployments",
		}
	case "VERCEL_ENV", "VERCEL_REGION", "VERCEL_GIT_COMMIT_SHA":
		return &RemapHint{
			Key:        key,
			Category:   "vercel_runtime",
			Severity:   "info",
			Advice:     "Vercel system variable — PopDeploy injects environment & commit metadata automatically during edge deploys.",
			TargetHint: "PopDeploy Deployments",
		}
	}
	if strings.HasPrefix(u, "SUPABASE_") || strings.HasPrefix(u, "NEXT_PUBLIC_SUPABASE_") {
		return &RemapHint{
			Key:        key,
			Category:   "supabase_storage",
			Severity:   "remap",
			Advice:     "Supabase-specific key detected — verify whether it should point to PopDeploy Postgres, R2 Storage, or Identity.",
			TargetHint: "PopDeploy Databases / Storage (R2)",
		}
	}
	if strings.HasPrefix(u, "VERCEL_") {
		return &RemapHint{
			Key:        key,
			Category:   "vercel_runtime",
			Severity:   "info",
			Advice:     "Vercel runtime variable — review whether your app still needs this on Cloudflare Workers / PopDeploy.",
			TargetHint: "PopDeploy Env Vars",
		}
	}
	return nil
}
