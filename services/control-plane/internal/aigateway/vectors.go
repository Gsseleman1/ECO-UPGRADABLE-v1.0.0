package aigateway

import (
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

var nonAlnumRe = regexp.MustCompile(`[^a-z0-9\s]+`)

// EmbedText generates a deterministic L2-normalized dense vector from text
// using weighted word tokens + character trigrams so semantically overlapping
// documents rank accurately without requiring external embedding API keys.
func EmbedText(text string, dims int) []float64 {
	if dims <= 0 {
		dims = 64
	}
	if dims > 1536 {
		dims = 1536
	}
	vec := make([]float64, dims)
	cleaned := strings.ToLower(nonAlnumRe.ReplaceAllString(text, " "))
	words := strings.Fields(cleaned)
	if len(words) == 0 {
		vec[0] = 1.0
		return vec
	}

	addFeature := func(feat string, weight float64) {
		h := fnv.New64a()
		_, _ = h.Write([]byte(feat))
		sum := h.Sum64()
		idx := int(sum % uint64(dims))
		sign := 1.0
		if (sum>>63)&1 == 1 {
			sign = -1.0
		}
		vec[idx] += sign * weight
	}

	for i, w := range words {
		if len(w) < 2 {
			continue
		}
		addFeature("w:"+w, 2.0)
		// Stem prefix for better morphological recall
		if len(w) >= 5 {
			addFeature("p:"+w[:4], 1.1)
		}
		// Character trigrams
		if len(w) >= 3 {
			for j := 0; j <= len(w)-3; j++ {
				addFeature("t:"+w[j:j+3], 0.45)
			}
		}
		// Word bigrams
		if i+1 < len(words) {
			addFeature("b:"+w+"_"+words[i+1], 1.25)
		}
	}

	return NormalizeVector(vec)
}

func NormalizeVector(v []float64) []float64 {
	out := make([]float64, len(v))
	var normSq float64
	for _, x := range v {
		normSq += x * x
	}
	if normSq == 0 {
		if len(out) > 0 {
			out[0] = 1.0
		}
		return out
	}
	inv := 1.0 / math.Sqrt(normSq)
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

func AlignVector(v []float64, dims int) []float64 {
	if len(v) == dims {
		return NormalizeVector(v)
	}
	out := make([]float64, dims)
	copy(out, v)
	return NormalizeVector(out)
}

func ComputeSimilarity(metric string, a, b []float64) (score float64, distance float64) {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n == 0 {
		return 0, 1
	}
	switch strings.ToLower(strings.TrimSpace(metric)) {
	case "l2":
		var sumSq float64
		for i := 0; i < n; i++ {
			d := a[i] - b[i]
			sumSq += d * d
		}
		dist := math.Sqrt(sumSq)
		return 1.0 / (1.0 + dist), dist
	case "inner_product":
		var dot float64
		for i := 0; i < n; i++ {
			dot += a[i] * b[i]
		}
		return dot, -dot
	default: // cosine
		var dot, na, nb float64
		for i := 0; i < n; i++ {
			dot += a[i] * b[i]
			na += a[i] * a[i]
			nb += b[i] * b[i]
		}
		denom := math.Sqrt(na) * math.Sqrt(nb)
		if denom == 0 {
			return 0, 1
		}
		sim := dot / denom
		return sim, 1.0 - sim
	}
}

func RankDocuments(metric string, queryVec []float64, docs []domain.AIVectorDocument, topK int) []domain.AIVectorSearchMatch {
	if topK <= 0 {
		topK = 5
	}
	if topK > 50 {
		topK = 50
	}
	matches := make([]domain.AIVectorSearchMatch, 0, len(docs))
	for _, doc := range docs {
		score, dist := ComputeSimilarity(metric, queryVec, doc.Embedding)
		matches = append(matches, domain.AIVectorSearchMatch{
			DocumentID: doc.ID,
			ExternalID: doc.ExternalID,
			Content:    doc.Content,
			Metadata:   doc.Metadata,
			Score:      math.Round(score*10000) / 10000,
			Distance:   math.Round(dist*10000) / 10000,
		})
	}
	slices.SortFunc(matches, func(a, b domain.AIVectorSearchMatch) int {
		if a.Score > b.Score {
			return -1
		}
		if a.Score < b.Score {
			return 1
		}
		return strings.Compare(a.DocumentID, b.DocumentID)
	})
	if len(matches) > topK {
		matches = matches[:topK]
	}
	return matches
}

func GeneratePgVectorSQL(col domain.AIVectorCollection, topK int) string {
	if topK <= 0 {
		topK = 5
	}
	safeTable := regexp.MustCompile(`[^a-z0-9_]+`).ReplaceAllString(strings.ToLower(col.Name), "_")
	if safeTable == "" {
		safeTable = "embeddings"
	}
	op := "<=>"
	opsClass := "vector_cosine_ops"
	switch col.DistanceMetric {
	case "l2":
		op = "<->"
		opsClass = "vector_l2_ops"
	case "inner_product":
		op = "<#>"
		opsClass = "vector_ip_ops"
	}
	return fmt.Sprintf(`-- PopDeploy pgvector SQL for collection %q
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS vec_%s (
  id TEXT PRIMARY KEY,
  content TEXT NOT NULL,
  metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
  embedding vector(%d) NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_vec_%s_hnsw
  ON vec_%s USING hnsw (embedding %s);

-- Top-%d similarity query:
SELECT id, content, metadata, 1 - (embedding %s $1::vector) AS score
FROM vec_%s
ORDER BY embedding %s $1::vector
LIMIT %d;`, col.Name, safeTable, col.Dimensions, safeTable, safeTable, opsClass, topK, op, safeTable, op, topK)
}
