package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func scanEmailTemplateRow(row pgx.Row) (domain.EmailTemplate, error) {
	var t domain.EmailTemplate
	err := row.Scan(
		&t.ID, &t.ProjectID, &t.Slug, &t.Name, &t.SubjectTemplate,
		&t.HTMLTemplate, &t.TextTemplate, &t.FromName, &t.UpdatedAt, &t.CreatedAt,
	)
	return t, err
}

func (p *PostgresStore) ListEmailTemplates(ctx context.Context, projectID string) ([]domain.EmailTemplate, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, slug, name, subject_template, html_template, text_template, from_name, updated_at, created_at
		FROM email_templates WHERE project_id=$1 ORDER BY updated_at DESC, slug ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.EmailTemplate, 0)
	for rows.Next() {
		t, err := scanEmailTemplateRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetEmailTemplate(ctx context.Context, projectID, templateID string) (domain.EmailTemplate, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, slug, name, subject_template, html_template, text_template, from_name, updated_at, created_at
		FROM email_templates WHERE id=$1 AND ($2='' OR project_id=$2)
	`, templateID, projectID)
	t, err := scanEmailTemplateRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.EmailTemplate{}, ErrNotFound
	}
	return t, err
}

func (p *PostgresStore) GetEmailTemplateBySlug(ctx context.Context, projectID, slug string) (domain.EmailTemplate, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, slug, name, subject_template, html_template, text_template, from_name, updated_at, created_at
		FROM email_templates WHERE project_id=$1 AND slug=$2
	`, projectID, slug)
	t, err := scanEmailTemplateRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.EmailTemplate{}, ErrNotFound
	}
	return t, err
}

func (p *PostgresStore) CreateEmailTemplate(ctx context.Context, tpl domain.EmailTemplate) (domain.EmailTemplate, error) {
	if tpl.ID == "" {
		tpl.ID = NewID("etpl")
	}
	now := time.Now().UTC()
	if tpl.CreatedAt.IsZero() {
		tpl.CreatedAt = now
	}
	if tpl.UpdatedAt.IsZero() {
		tpl.UpdatedAt = now
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO email_templates (
			id, project_id, slug, name, subject_template, html_template, text_template, from_name, updated_at, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
	`, tpl.ID, tpl.ProjectID, tpl.Slug, tpl.Name, tpl.SubjectTemplate,
		tpl.HTMLTemplate, tpl.TextTemplate, tpl.FromName, tpl.UpdatedAt, tpl.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "23505") {
			return domain.EmailTemplate{}, ErrConflict
		}
		return domain.EmailTemplate{}, err
	}
	return tpl, nil
}

func (p *PostgresStore) UpdateEmailTemplate(ctx context.Context, tpl domain.EmailTemplate) (domain.EmailTemplate, error) {
	tpl.UpdatedAt = time.Now().UTC()
	tag, err := p.pool.Exec(ctx, `
		UPDATE email_templates
		SET slug=$1, name=$2, subject_template=$3, html_template=$4, text_template=$5, from_name=$6, updated_at=$7
		WHERE id=$8 AND project_id=$9
	`, tpl.Slug, tpl.Name, tpl.SubjectTemplate, tpl.HTMLTemplate,
		tpl.TextTemplate, tpl.FromName, tpl.UpdatedAt, tpl.ID, tpl.ProjectID)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "23505") {
			return domain.EmailTemplate{}, ErrConflict
		}
		return domain.EmailTemplate{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.EmailTemplate{}, ErrNotFound
	}
	return tpl, nil
}

func (p *PostgresStore) DeleteEmailTemplate(ctx context.Context, projectID, templateID string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM email_templates WHERE id=$1 AND project_id=$2`, templateID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) CreateEmailDelivery(ctx context.Context, d domain.EmailDelivery) (domain.EmailDelivery, error) {
	if d.ID == "" {
		d.ID = NewID("edlv")
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO email_deliveries (
			id, project_id, template_slug, to_email, subject_rendered,
			provider, status, provider_message_id, error_message, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
	`, d.ID, d.ProjectID, d.TemplateSlug, d.ToEmail, d.SubjectRendered,
		d.Provider, d.Status, d.ProviderMessageID, d.ErrorMessage, d.CreatedAt)
	if err != nil {
		return domain.EmailDelivery{}, err
	}
	return d, nil
}

func (p *PostgresStore) ListEmailDeliveries(ctx context.Context, projectID string, limit int) ([]domain.EmailDelivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, template_slug, to_email, subject_rendered,
		       provider, status, provider_message_id, error_message, created_at
		FROM email_deliveries WHERE project_id=$1 ORDER BY created_at DESC LIMIT $2
	`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.EmailDelivery, 0)
	for rows.Next() {
		var d domain.EmailDelivery
		if err := rows.Scan(
			&d.ID, &d.ProjectID, &d.TemplateSlug, &d.ToEmail, &d.SubjectRendered,
			&d.Provider, &d.Status, &d.ProviderMessageID, &d.ErrorMessage, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
