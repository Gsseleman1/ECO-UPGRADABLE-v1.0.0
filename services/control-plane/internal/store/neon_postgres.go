package store

import (
	"context"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Milestone 2: live Neon tenant Postgres metadata ----------
//
// Provider metadata lives in columns added by migrations/020_neon_databases.sql. It is loaded
// with a follow-up query so the historical dbCols list and scanDatabase stay untouched.

const neonMetaCols = `COALESCE(provider,'stub'), COALESCE(external_project_id,''), COALESCE(external_branch_id,''), ` +
	`COALESCE(neon_region,''), COALESCE(neon_host,''), COALESCE(neon_database,''), COALESCE(neon_role,''), ` +
	`COALESCE(connection_uri_pooled_enc,''), COALESCE(connection_uri_direct_enc,'')`

func neonMetaDest(db *domain.DatabaseInstance) []any {
	return []any{&db.Provider, &db.ExternalProjectID, &db.ExternalBranchID, &db.NeonRegion, &db.NeonHost,
		&db.NeonDatabase, &db.NeonRole, &db.ConnectionURIPooledEnc, &db.ConnectionURIDirectEnc}
}

// NormalizeDatabaseProvider fills Provider from ProvisionMode for rows created before Milestone 2.
func NormalizeDatabaseProvider(db *domain.DatabaseInstance) {
	if db.Provider == "" {
		if db.ProvisionMode == "local_postgres" {
			db.Provider = "local_postgres"
		} else {
			db.Provider = "stub"
		}
	}
}

func copyNeonMeta(dst *domain.DatabaseInstance, src domain.DatabaseInstance) {
	dst.Provider, dst.ExternalProjectID, dst.ExternalBranchID = src.Provider, src.ExternalProjectID, src.ExternalBranchID
	dst.NeonRegion, dst.NeonHost, dst.NeonDatabase, dst.NeonRole = src.NeonRegion, src.NeonHost, src.NeonDatabase, src.NeonRole
	dst.ConnectionURIPooledEnc, dst.ConnectionURIDirectEnc = src.ConnectionURIPooledEnc, src.ConnectionURIDirectEnc
	NormalizeDatabaseProvider(dst)
}

func (s *PostgresStore) attachNeonMeta(ctx context.Context, dbs []*domain.DatabaseInstance) error {
	if len(dbs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(dbs))
	byID := map[string]*domain.DatabaseInstance{}
	for _, db := range dbs {
		ids = append(ids, db.ID)
		byID[db.ID] = db
	}
	rows, err := s.pool.Query(ctx, `SELECT id, `+neonMetaCols+` FROM database_instances WHERE id = ANY($1)`, ids)
	if err != nil {
		return mapPGError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var tmp domain.DatabaseInstance
		dest := append([]any{&id}, neonMetaDest(&tmp)...)
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		if db, ok := byID[id]; ok {
			copyNeonMeta(db, tmp)
		}
	}
	return mapPGError(rows.Err())
}

// SetDatabaseProviderMeta persists provider/Neon metadata for an existing database.
func (s *PostgresStore) SetDatabaseProviderMeta(ctx context.Context, db domain.DatabaseInstance) error {
	NormalizeDatabaseProvider(&db)
	tag, err := s.pool.Exec(ctx, `UPDATE database_instances SET provider=$3, external_project_id=$4, external_branch_id=$5,
		neon_region=$6, neon_host=$7, neon_database=$8, neon_role=$9, connection_uri_pooled_enc=$10, connection_uri_direct_enc=$11
		WHERE project_id=$1 AND id=$2`,
		db.ProjectID, db.ID, db.Provider, db.ExternalProjectID, db.ExternalBranchID, db.NeonRegion, db.NeonHost, db.NeonDatabase, db.NeonRole,
		db.ConnectionURIPooledEnc, db.ConnectionURIDirectEnc)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
