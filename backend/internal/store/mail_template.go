package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// MailTemplate is one row of sys_mail_template: the database half of a
// code-defined mail template. The code, category and defaults live in
// internal/mailtemplate; the row only carries the operator-toggled enabled
// state and audit stamps.
type MailTemplate struct {
	ID        uint64    `json:"-"`
	Code      string    `json:"code"`
	Category  string    `json:"category"`
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updatedAt"`
	UpdatedBy uint64    `json:"updatedBy"`
}

// MailTemplateContent is one language override row. Absent rows mean "use the
// code default"; a row exists only after an operator saved an edit.
type MailTemplateContent struct {
	Lang        string
	Subject     string
	Content     string
	TextContent string
	UpdatedAt   time.Time
	UpdatedBy   uint64
}

// ListMailTemplates returns every catalogue row ordered by id (registration
// order). Callers merge it with mailtemplate.All so a missing seed row still
// surfaces with code defaults.
func (r *AuthRepository) ListMailTemplates(ctx context.Context) ([]MailTemplate, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	rows, err := db.QueryContext(ctx, sqlQuery("ListMailTemplatesSelectSysMailTemplate"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]MailTemplate, 0, 5)
	for rows.Next() {
		var item MailTemplate
		var createdAt time.Time
		if err := rows.Scan(
			&item.ID, &item.Code, &item.Category, &item.Enabled,
			&createdAt, &item.UpdatedAt, &item.UpdatedBy,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// MailTemplateByCode loads one catalogue row. A missing row reports
// ErrNotFound.
func (r *AuthRepository) MailTemplateByCode(ctx context.Context, code string) (MailTemplate, error) {
	db := r.platformHandle()
	if db == nil {
		return MailTemplate{}, ErrNotFound
	}
	var item MailTemplate
	var createdAt time.Time
	err := db.QueryRowContext(ctx, sqlQuery("MailTemplateByCodeSelectSysMailTemplate"), code).Scan(
		&item.ID, &item.Code, &item.Category, &item.Enabled,
		&createdAt, &item.UpdatedAt, &item.UpdatedBy,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return MailTemplate{}, ErrNotFound
	}
	if err != nil {
		return MailTemplate{}, err
	}
	return item, nil
}

// MailTemplateContentsByCode returns every language override for one template
// keyed by language.
func (r *AuthRepository) MailTemplateContentsByCode(ctx context.Context, code string) (map[string]MailTemplateContent, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	rows, err := db.QueryContext(ctx, sqlQuery("MailTemplateContentsByCodeSelectSysMailTemplateContent"), code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[string]MailTemplateContent)
	for rows.Next() {
		var item MailTemplateContent
		if err := rows.Scan(
			&item.Lang, &item.Subject, &item.Content, &item.TextContent,
			&item.UpdatedAt, &item.UpdatedBy,
		); err != nil {
			return nil, err
		}
		items[item.Lang] = item
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// MailTemplateContentRow is one override row tagged with its template code,
// used by list views that need every language of every template in one query.
type MailTemplateContentRow struct {
	Code        string
	Lang        string
	Subject     string
	Content     string
	TextContent string
	UpdatedAt   time.Time
	UpdatedBy   uint64
}

// MailTemplateContentRows returns every override row across all templates in
// a single query, ordered by template registration order then language. List
// callers group by Code instead of issuing one query per template.
func (r *AuthRepository) MailTemplateContentRows(ctx context.Context) ([]MailTemplateContentRow, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	rows, err := db.QueryContext(ctx, sqlQuery("MailTemplateContentRowsSelectSysMailTemplateContent"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]MailTemplateContentRow, 0, 10)
	for rows.Next() {
		var item MailTemplateContentRow
		if err := rows.Scan(
			&item.Code, &item.Lang, &item.Subject, &item.Content, &item.TextContent,
			&item.UpdatedAt, &item.UpdatedBy,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// SaveMailTemplateContent upserts the override row for (code, lang). An
// unknown template code reports ErrNotFound.
func (r *AuthRepository) SaveMailTemplateContent(ctx context.Context, code, lang, subject, content, textContent string, operatorID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		sqlQuery("UpsertMailTemplateContentInsertSysMailTemplateContent"),
		code, lang, subject, content, textContent, operatorID,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, sqlQuery("TouchMailTemplateUpdateSysMailTemplate"), code, operatorID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetMailTemplateEnabled toggles one template. The handler enforces the
// DisableLocked guard; the store only persists.
func (r *AuthRepository) SetMailTemplateEnabled(ctx context.Context, code string, enabled bool, operatorID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	res, err := db.ExecContext(ctx,
		sqlQuery("SetMailTemplateEnabledUpdateSysMailTemplate"),
		code, enabled, operatorID,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMailTemplateContent removes one language override row, restoring the
// code default for that language. Used when a save normalizes to "no real
// difference". An unknown template code reports ErrNotFound.
func (r *AuthRepository) DeleteMailTemplateContent(ctx context.Context, code, lang string, operatorID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		sqlQuery("DeleteMailTemplateContentByLangDeleteSysMailTemplateContent"), code, lang,
	); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, sqlQuery("TouchMailTemplateUpdateSysMailTemplate"), code, operatorID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// ResetMailTemplate deletes language overrides for code, restoring the code
// defaults. An empty lang clears every language; otherwise only that one row
// is removed.
func (r *AuthRepository) ResetMailTemplate(ctx context.Context, code, lang string, operatorID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if lang == "" {
		if _, err := tx.ExecContext(ctx, sqlQuery("ResetMailTemplateDeleteSysMailTemplateContent"), code); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			sqlQuery("DeleteMailTemplateContentByLangDeleteSysMailTemplateContent"), code, lang,
		); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, sqlQuery("TouchMailTemplateUpdateSysMailTemplate"), code, operatorID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}
