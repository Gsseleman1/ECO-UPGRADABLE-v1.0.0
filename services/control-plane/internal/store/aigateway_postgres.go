package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (p *PostgresStore) GetAIGatewayConfig(ctx context.Context, projectID string) (domain.AIGatewayConfig, error) {
	var cfg domain.AIGatewayConfig
	var fallbacksJSON string
	err := p.pool.QueryRow(ctx, `
		SELECT project_id, enabled, default_provider, default_model, fallback_providers_json,
		       cache_enabled, cache_ttl_seconds, monthly_budget_usd, rate_limit_rpm,
		       provider_keys_encrypted_json, updated_at
		FROM ai_gateway_configs
		WHERE project_id = $1
	`, projectID).Scan(
		&cfg.ProjectID, &cfg.Enabled, &cfg.DefaultProvider, &cfg.DefaultModel, &fallbacksJSON,
		&cfg.CacheEnabled, &cfg.CacheTTLSeconds, &cfg.MonthlyBudgetUSD, &cfg.RateLimitRPM,
		&cfg.ProviderKeysEncryptedJSON, &cfg.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultAIGatewayConfig(projectID), nil
	}
	if err != nil {
		return domain.AIGatewayConfig{}, err
	}
	_ = json.Unmarshal([]byte(fallbacksJSON), &cfg.FallbackProviders)
	if cfg.FallbackProviders == nil {
		cfg.FallbackProviders = []string{}
	}
	return cfg, nil
}

func (p *PostgresStore) UpsertAIGatewayConfig(ctx context.Context, cfg domain.AIGatewayConfig) (domain.AIGatewayConfig, error) {
	if cfg.UpdatedAt.IsZero() {
		cfg.UpdatedAt = time.Now().UTC()
	}
	if cfg.ProviderKeysEncryptedJSON == "" {
		cfg.ProviderKeysEncryptedJSON = "{}"
	}
	fbBytes, _ := json.Marshal(cfg.FallbackProviders)
	if len(fbBytes) == 0 || string(fbBytes) == "null" {
		fbBytes = []byte("[]")
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO ai_gateway_configs (
			project_id, enabled, default_provider, default_model, fallback_providers_json,
			cache_enabled, cache_ttl_seconds, monthly_budget_usd, rate_limit_rpm,
			provider_keys_encrypted_json, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (project_id) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			default_provider = EXCLUDED.default_provider,
			default_model = EXCLUDED.default_model,
			fallback_providers_json = EXCLUDED.fallback_providers_json,
			cache_enabled = EXCLUDED.cache_enabled,
			cache_ttl_seconds = EXCLUDED.cache_ttl_seconds,
			monthly_budget_usd = EXCLUDED.monthly_budget_usd,
			rate_limit_rpm = EXCLUDED.rate_limit_rpm,
			provider_keys_encrypted_json = EXCLUDED.provider_keys_encrypted_json,
			updated_at = EXCLUDED.updated_at
	`, cfg.ProjectID, cfg.Enabled, cfg.DefaultProvider, cfg.DefaultModel, string(fbBytes),
		cfg.CacheEnabled, cfg.CacheTTLSeconds, cfg.MonthlyBudgetUSD, cfg.RateLimitRPM,
		cfg.ProviderKeysEncryptedJSON, cfg.UpdatedAt)
	if err != nil {
		return domain.AIGatewayConfig{}, err
	}
	return cfg, nil
}

func (p *PostgresStore) InsertAIGatewayRequest(ctx context.Context, req domain.AIGatewayRequest) (domain.AIGatewayRequest, error) {
	if req.ID == "" {
		req.ID = NewID("aireq")
	}
	if req.CreatedAt.IsZero() {
		req.CreatedAt = time.Now().UTC()
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO ai_gateway_requests (
			id, project_id, provider, model, prompt_hash, cache_hit,
			prompt_tokens, completion_tokens, total_tokens, cost_usd,
			latency_ms, status_code, fallback_used, error_message, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
	`, req.ID, req.ProjectID, req.Provider, req.Model, req.PromptHash, req.CacheHit,
		req.PromptTokens, req.CompletionTokens, req.TotalTokens, req.CostUSD,
		req.LatencyMS, req.StatusCode, req.FallbackUsed, req.ErrorMessage, req.CreatedAt)
	if err != nil {
		return domain.AIGatewayRequest{}, err
	}
	return req, nil
}

func (p *PostgresStore) ListAIGatewayRequests(ctx context.Context, projectID string, since time.Time, limit int) ([]domain.AIGatewayRequest, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, provider, model, prompt_hash, cache_hit,
		       prompt_tokens, completion_tokens, total_tokens, cost_usd,
		       latency_ms, status_code, fallback_used, error_message, created_at
		FROM ai_gateway_requests
		WHERE project_id = $1 AND created_at >= $2
		ORDER BY created_at DESC, id DESC
		LIMIT $3
	`, projectID, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AIGatewayRequest, 0)
	for rows.Next() {
		var r domain.AIGatewayRequest
		if err := rows.Scan(
			&r.ID, &r.ProjectID, &r.Provider, &r.Model, &r.PromptHash, &r.CacheHit,
			&r.PromptTokens, &r.CompletionTokens, &r.TotalTokens, &r.CostUSD,
			&r.LatencyMS, &r.StatusCode, &r.FallbackUsed, &r.ErrorMessage, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *PostgresStore) SumAIGatewayMonthlySpend(ctx context.Context, projectID string, monthStart time.Time) (float64, error) {
	var total float64
	err := p.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(cost_usd), 0)
		FROM ai_gateway_requests
		WHERE project_id = $1 AND created_at >= $2
	`, projectID, monthStart).Scan(&total)
	return total, err
}

func (p *PostgresStore) ListAIVectorCollections(ctx context.Context, projectID string) ([]domain.AIVectorCollection, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT c.id, c.project_id, c.name, c.dimensions, c.distance_metric,
		       c.embedding_model, c.pgvector_enabled, c.created_at,
		       (SELECT COUNT(*) FROM ai_vector_documents d WHERE d.collection_id = c.id) AS doc_count
		FROM ai_vector_collections c
		WHERE c.project_id = $1
		ORDER BY c.created_at DESC, c.name ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AIVectorCollection, 0)
	for rows.Next() {
		var c domain.AIVectorCollection
		if err := rows.Scan(
			&c.ID, &c.ProjectID, &c.Name, &c.Dimensions, &c.DistanceMetric,
			&c.EmbeddingModel, &c.PgVectorEnabled, &c.CreatedAt, &c.DocumentCount,
		); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetAIVectorCollection(ctx context.Context, projectID, collectionID string) (domain.AIVectorCollection, error) {
	var c domain.AIVectorCollection
	err := p.pool.QueryRow(ctx, `
		SELECT c.id, c.project_id, c.name, c.dimensions, c.distance_metric,
		       c.embedding_model, c.pgvector_enabled, c.created_at,
		       (SELECT COUNT(*) FROM ai_vector_documents d WHERE d.collection_id = c.id) AS doc_count
		FROM ai_vector_collections c
		WHERE c.id = $1 AND c.project_id = $2
	`, collectionID, projectID).Scan(
		&c.ID, &c.ProjectID, &c.Name, &c.Dimensions, &c.DistanceMetric,
		&c.EmbeddingModel, &c.PgVectorEnabled, &c.CreatedAt, &c.DocumentCount,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AIVectorCollection{}, ErrNotFound
	}
	return c, err
}

func (p *PostgresStore) CreateAIVectorCollection(ctx context.Context, col domain.AIVectorCollection) (domain.AIVectorCollection, error) {
	if col.ID == "" {
		col.ID = NewID("veccol")
	}
	if col.CreatedAt.IsZero() {
		col.CreatedAt = time.Now().UTC()
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO ai_vector_collections (
			id, project_id, name, dimensions, distance_metric, embedding_model, pgvector_enabled, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
	`, col.ID, col.ProjectID, col.Name, col.Dimensions, col.DistanceMetric, col.EmbeddingModel, col.PgVectorEnabled, col.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.AIVectorCollection{}, ErrConflict
		}
		return domain.AIVectorCollection{}, err
	}
	return col, nil
}

func (p *PostgresStore) DeleteAIVectorCollection(ctx context.Context, projectID, collectionID string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM ai_vector_collections WHERE id = $1 AND project_id = $2`, collectionID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) UpsertAIVectorDocument(ctx context.Context, doc domain.AIVectorDocument) (domain.AIVectorDocument, error) {
	if doc.ID == "" {
		doc.ID = NewID("vecdoc")
	}
	if doc.CreatedAt.IsZero() {
		doc.CreatedAt = time.Now().UTC()
	}
	metaBytes, _ := json.Marshal(doc.Metadata)
	if len(metaBytes) == 0 || string(metaBytes) == "null" {
		metaBytes = []byte("{}")
	}
	embBytes, _ := json.Marshal(doc.Embedding)
	if len(embBytes) == 0 || string(embBytes) == "null" {
		embBytes = []byte("[]")
	}
	if doc.ExternalID != "" {
		var existingID string
		err := p.pool.QueryRow(ctx, `
			SELECT id FROM ai_vector_documents
			WHERE collection_id = $1 AND project_id = $2 AND external_id = $3
			LIMIT 1
		`, doc.CollectionID, doc.ProjectID, doc.ExternalID).Scan(&existingID)
		if err == nil && existingID != "" {
			doc.ID = existingID
			_, err = p.pool.Exec(ctx, `
				UPDATE ai_vector_documents
				SET content = $1, metadata_json = $2, embedding_json = $3
				WHERE id = $4
			`, doc.Content, string(metaBytes), string(embBytes), doc.ID)
			return doc, err
		}
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO ai_vector_documents (
			id, collection_id, project_id, external_id, content, metadata_json, embedding_json, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
	`, doc.ID, doc.CollectionID, doc.ProjectID, doc.ExternalID, doc.Content, string(metaBytes), string(embBytes), doc.CreatedAt)
	if err != nil {
		return domain.AIVectorDocument{}, err
	}
	return doc, nil
}

func (p *PostgresStore) ListAIVectorDocuments(ctx context.Context, projectID, collectionID string, limit int) ([]domain.AIVectorDocument, error) {
	if limit <= 0 {
		limit = 2000
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, collection_id, project_id, external_id, content, metadata_json, embedding_json, created_at
		FROM ai_vector_documents
		WHERE collection_id = $1 AND project_id = $2
		ORDER BY created_at DESC, id DESC
		LIMIT $3
	`, collectionID, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AIVectorDocument, 0)
	for rows.Next() {
		var d domain.AIVectorDocument
		var metaJSON, embJSON string
		if err := rows.Scan(
			&d.ID, &d.CollectionID, &d.ProjectID, &d.ExternalID, &d.Content, &metaJSON, &embJSON, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(metaJSON), &d.Metadata)
		if d.Metadata == nil {
			d.Metadata = map[string]any{}
		}
		_ = json.Unmarshal([]byte(embJSON), &d.Embedding)
		out = append(out, d)
	}
	return out, rows.Err()
}
