package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SmsTemplate is one row of sys_sms_template: the database half of a
// code-defined SMS scene template. The code, category and defaults live in
// internal/smstemplate; the row carries the operator-toggled enabled state,
// the per-scene provider template id override and audit stamps.
type SmsTemplate struct {
	ID                 uint64    `json:"-"`
	Code               string    `json:"code"`
	Category           string    `json:"category"`
	ProviderTemplateID string    `json:"providerTemplateId"`
	Enabled            bool      `json:"enabled"`
	UpdatedAt          time.Time `json:"updatedAt"`
	UpdatedBy          uint64    `json:"updatedBy"`
}

// SmsTemplateContent is one language override row. Absent rows mean "use the
// code default"; a row exists only after an operator saved an edit.
type SmsTemplateContent struct {
	Lang      string
	Content   string
	UpdatedAt time.Time
	UpdatedBy uint64
}

// ListSmsTemplates returns every catalogue row ordered by id (registration
// order). Callers merge it with smstemplate.All so a missing seed row still
// surfaces with code defaults.
func (r *AuthRepository) ListSmsTemplates(ctx context.Context) ([]SmsTemplate, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	rows, err := db.QueryContext(ctx, sqlQuery("ListSmsTemplatesSelectSysSmsTemplate"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SmsTemplate, 0, 5)
	for rows.Next() {
		var item SmsTemplate
		var createdAt time.Time
		if err := rows.Scan(
			&item.ID, &item.Code, &item.Category, &item.ProviderTemplateID, &item.Enabled,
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

// SmsTemplateByCode loads one catalogue row. A missing row reports ErrNotFound.
func (r *AuthRepository) SmsTemplateByCode(ctx context.Context, code string) (SmsTemplate, error) {
	db := r.platformHandle()
	if db == nil {
		return SmsTemplate{}, ErrNotFound
	}
	var item SmsTemplate
	var createdAt time.Time
	err := db.QueryRowContext(ctx, sqlQuery("SmsTemplateByCodeSelectSysSmsTemplate"), code).Scan(
		&item.ID, &item.Code, &item.Category, &item.ProviderTemplateID, &item.Enabled,
		&createdAt, &item.UpdatedAt, &item.UpdatedBy,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return SmsTemplate{}, ErrNotFound
	}
	if err != nil {
		return SmsTemplate{}, err
	}
	return item, nil
}

// SmsTemplateContentsByCode returns every language override for one template
// keyed by language.
func (r *AuthRepository) SmsTemplateContentsByCode(ctx context.Context, code string) (map[string]SmsTemplateContent, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	rows, err := db.QueryContext(ctx, sqlQuery("SmsTemplateContentsByCodeSelectSysSmsTemplateContent"), code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[string]SmsTemplateContent)
	for rows.Next() {
		var item SmsTemplateContent
		if err := rows.Scan(
			&item.Lang, &item.Content, &item.UpdatedAt, &item.UpdatedBy,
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

// SmsTemplateContentRows returns every override row across all templates in a
// single query, ordered by template registration order then language. List
// callers group by Code instead of issuing one query per template.
type SmsTemplateContentRow struct {
	Code      string
	Lang      string
	Content   string
	UpdatedAt time.Time
	UpdatedBy uint64
}

func (r *AuthRepository) SmsTemplateContentRows(ctx context.Context) ([]SmsTemplateContentRow, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	rows, err := db.QueryContext(ctx, sqlQuery("SmsTemplateContentRowsSelectSysSmsTemplateContent"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SmsTemplateContentRow, 0, 10)
	for rows.Next() {
		var item SmsTemplateContentRow
		if err := rows.Scan(
			&item.Code, &item.Lang, &item.Content, &item.UpdatedAt, &item.UpdatedBy,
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

// SaveSmsTemplateContent upserts the override row for (code, lang) and, when
// providerTemplateID is non-nil, also records the per-scene provider template
// id override. An unknown template code reports ErrNotFound.
func (r *AuthRepository) SaveSmsTemplateContent(ctx context.Context, code, lang, content string, providerTemplateID *string, operatorID uint64) error {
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
		sqlQuery("UpsertSmsTemplateContentInsertSysSmsTemplateContent"),
		code, lang, content, operatorID,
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
	if providerTemplateID != nil {
		if _, err := tx.ExecContext(ctx, sqlQuery("SetSmsTemplateProviderIDUpdateSysSmsTemplate"), code, *providerTemplateID, operatorID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, sqlQuery("TouchSmsTemplateUpdateSysSmsTemplate"), code, operatorID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetSmsTemplateEnabled toggles one template. The handler enforces the
// DisableLocked guard; the store only persists.
func (r *AuthRepository) SetSmsTemplateEnabled(ctx context.Context, code string, enabled bool, operatorID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	res, err := db.ExecContext(ctx,
		sqlQuery("SetSmsTemplateEnabledUpdateSysSmsTemplate"),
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

// DeleteSmsTemplateContent removes one language override row, restoring the
// code default for that language. Used when a save normalizes to "no real
// difference". An unknown template code reports ErrNotFound.
func (r *AuthRepository) DeleteSmsTemplateContent(ctx context.Context, code, lang string, operatorID uint64) error {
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
		sqlQuery("DeleteSmsTemplateContentByLangDeleteSysSmsTemplateContent"), code, lang,
	); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, sqlQuery("TouchSmsTemplateUpdateSysSmsTemplate"), code, operatorID)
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

// ResetSmsTemplate deletes language overrides for code, restoring the code
// defaults. An empty lang clears every language; otherwise only that one row
// is removed.
func (r *AuthRepository) ResetSmsTemplate(ctx context.Context, code, lang string, operatorID uint64) error {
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
		if _, err := tx.ExecContext(ctx, sqlQuery("ResetSmsTemplateDeleteSysSmsTemplateContent"), code); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			sqlQuery("DeleteSmsTemplateContentByLangDeleteSysSmsTemplateContent"), code, lang,
		); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, sqlQuery("TouchSmsTemplateUpdateSysSmsTemplate"), code, operatorID)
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
