package services

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"woqu/backend/internal/db"
	"woqu/backend/internal/models"
)

type PageService struct {
	store           *db.Store
	versionSvc      *VersionService
	linkSvc         *LinkService
	onPageIndexed   func(pageID string)
}

func NewPageService(store *db.Store, versionSvc *VersionService, linkSvc *LinkService) *PageService {
	return &PageService{
		store:      store,
		versionSvc: versionSvc,
		linkSvc:    linkSvc,
	}
}

// SetOnPageIndexed registers an optional callback (e.g. async embedding computation) after page chunks are updated.
func (s *PageService) SetOnPageIndexed(fn func(pageID string)) {
	s.onPageIndexed = fn
}

type CreatePageInput struct {
	ParentID    *string         `json:"parent_id"`
	DatabaseID  *string         `json:"database_id"`
	Title       string          `json:"title"`
	Icon        string          `json:"icon"`
	CoverURL    string          `json:"cover_url"`
	IsDatabase  bool            `json:"is_database"`
	ContentJSON json.RawMessage `json:"content_json"`
	Summary     string          `json:"summary"`
	Tags        []string        `json:"tags"`
	Properties  map[string]any  `json:"properties"`
	IsFullWidth bool            `json:"is_full_width"`
}

// ErrPageConflict indicates a page was modified concurrently since the client's last observed updated_at.
var ErrPageConflict = errors.New("页面已被其他窗口更新，请刷新后重试")

// PageConflictError carries the current server updated_at timestamp for optimistic concurrency recovery.
type PageConflictError struct {
	CurrentUpdatedAt string
}

func (e *PageConflictError) Error() string {
	return ErrPageConflict.Error()
}

func (e *PageConflictError) Unwrap() error {
	return ErrPageConflict
}

type UpdatePageInput struct {
	ParentID          *string          `json:"parent_id"`
	HasParentID       bool             `json:"-"`
	Title             *string          `json:"title"`
	Icon              *string          `json:"icon"`
	CoverURL          *string          `json:"cover_url"`
	ContentJSON       *json.RawMessage `json:"content_json"`
	Summary           *string          `json:"summary"`
	Tags              *[]string        `json:"tags"`
	Properties        map[string]any   `json:"properties"`
	IsFavorite        *bool            `json:"is_favorite"`
	IsFullWidth       *bool            `json:"is_full_width"`
	VersionNote       string           `json:"version_note"`
	ExpectedUpdatedAt *string          `json:"expected_updated_at,omitempty"`
}

// UpdatePageRequest is an alias for UpdatePageInput.
type UpdatePageRequest = UpdatePageInput

func validateContentJSON(raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errors.New("content_json 必须是有效的 JSON 对象")
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return errors.New("content_json 格式无效")
	}
	return nil
}

func (s *PageService) CreatePage(in CreatePageInput) (*models.Page, error) {
	tx, err := s.store.DB().Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	p, err := s.createPageTx(tx, in)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.syncPageLinksPostCommit(p.ID, p.ContentJSON)
	s.notifyPageIndexed(p.ID)
	return p, nil
}

func (s *PageService) createPageTx(tx *sql.Tx, in CreatePageInput) (*models.Page, error) {
	if in.ParentID != nil {
		pid := strings.TrimSpace(*in.ParentID)
		if pid == "" {
			in.ParentID = nil
		} else {
			in.ParentID = &pid
			parent, err := s.getPageTx(tx, pid)
			if err != nil {
				return nil, errors.New("父页面不存在")
			}
			if parent.IsTrashed {
				return nil, errors.New("无法在已删除的页面下创建子页面")
			}
			if parent.DatabaseID != nil {
				return nil, errors.New("无法在数据库条目下创建子页面")
			}
		}
	}

	id := uuid.NewString()
	now := time.Now().UTC().Format(utcNanoLayout)

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "无标题"
	}
	contentRaw := in.ContentJSON
	if len(bytes.TrimSpace(contentRaw)) == 0 {
		contentRaw = json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)
	} else if err := validateContentJSON(contentRaw); err != nil {
		return nil, err
	}
	tags := in.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsBytes, _ := json.Marshal(tags)
	props := in.Properties
	if props == nil {
		props = map[string]any{}
	}
	propsBytes, _ := json.Marshal(props)
	plainText := ExtractPlainText(contentRaw)

	var maxPos sql.NullFloat64
	if in.DatabaseID != nil {
		_ = tx.QueryRow(`SELECT MAX(position) FROM pages WHERE database_id = ? AND is_trashed = 0`, *in.DatabaseID).Scan(&maxPos)
	} else if in.ParentID == nil {
		_ = tx.QueryRow(`SELECT MAX(position) FROM pages WHERE parent_id IS NULL AND database_id IS NULL AND is_trashed = 0`).Scan(&maxPos)
	} else {
		_ = tx.QueryRow(`SELECT MAX(position) FROM pages WHERE parent_id = ? AND is_trashed = 0`, *in.ParentID).Scan(&maxPos)
	}
	pos := 1000.0
	if maxPos.Valid {
		pos = maxPos.Float64 + 1000.0
	}

	isDBInt := 0
	if in.IsDatabase {
		isDBInt = 1
	}
	isFullInt := 0
	if in.IsFullWidth {
		isFullInt = 1
	}

	_, err := tx.Exec(`
		INSERT INTO pages (
			id, parent_id, database_id, title, icon, cover_url, is_database,
			content_json, plain_text, summary, tags_json, properties_json,
			position, is_favorite, is_full_width, is_trashed, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 0, ?, ?)`,
		id, in.ParentID, in.DatabaseID, title, in.Icon, in.CoverURL, isDBInt,
		string(contentRaw), plainText, in.Summary, string(tagsBytes), string(propsBytes),
		pos, isFullInt, now, now)
	if err != nil {
		return nil, err
	}

	if err := s.syncPageFTSAndChunksTx(tx, id, title, plainText, in.Summary, tags, contentRaw, now); err != nil {
		return nil, err
	}
	return s.getPageTx(tx, id)
}

func (s *PageService) getPageTx(tx *sql.Tx, id string) (*models.Page, error) {
	row := tx.QueryRow(`
		SELECT id, parent_id, database_id, title, icon, cover_url, is_database,
		       content_json, plain_text, summary, tags_json, properties_json,
		       position, is_favorite, is_full_width, is_trashed, trashed_at, created_at, updated_at
		FROM pages WHERE id = ?`, id)
	return scanPage(row)
}

func (s *PageService) GetPage(id string) (*models.Page, error) {
	row := s.store.ReadDB().QueryRow(`
		SELECT id, parent_id, database_id, title, icon, cover_url, is_database,
		       content_json, plain_text, summary, tags_json, properties_json,
		       position, is_favorite, is_full_width, is_trashed, trashed_at, created_at, updated_at
		FROM pages WHERE id = ?`, id)
	return scanPage(row)
}

func scanPage(scanner interface{ Scan(dest ...any) error }) (*models.Page, error) {
	var p models.Page
	var parentID, dbID, trashedAt sql.NullString
	var isDB, isFav, isFull, isTrashed int
	var contentStr, tagsStr, propsStr string

	err := scanner.Scan(
		&p.ID, &parentID, &dbID, &p.Title, &p.Icon, &p.CoverURL, &isDB,
		&contentStr, &p.PlainText, &p.Summary, &tagsStr, &propsStr,
		&p.Position, &isFav, &isFull, &isTrashed, &trashedAt, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if parentID.Valid {
		p.ParentID = &parentID.String
	}
	if dbID.Valid {
		p.DatabaseID = &dbID.String
	}
	if trashedAt.Valid {
		p.TrashedAt = &trashedAt.String
	}
	p.IsDatabase = isDB == 1
	p.IsFavorite = isFav == 1
	p.IsFullWidth = isFull == 1
	p.IsTrashed = isTrashed == 1
	p.ContentJSON = json.RawMessage(contentStr)
	_ = json.Unmarshal([]byte(tagsStr), &p.Tags)
	if p.Tags == nil {
		p.Tags = []string{}
	}
	_ = json.Unmarshal([]byte(propsStr), &p.Properties)
	if p.Properties == nil {
		p.Properties = map[string]any{}
	}
	return &p, nil
}

// ListTree returns standalone pages (not database rows) for the sidebar navigation tree.
func (s *PageService) ListTree() ([]models.PageTreeItem, error) {
	rows, err := s.store.ReadDB().Query(`
		SELECT id, parent_id, database_id, title, icon, is_database, position, is_favorite, updated_at
		FROM pages
		WHERE is_trashed = 0 AND database_id IS NULL
		ORDER BY position ASC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []models.PageTreeItem
	for rows.Next() {
		var item models.PageTreeItem
		var parentID, dbID sql.NullString
		var isDB, isFav int
		if err := rows.Scan(&item.ID, &parentID, &dbID, &item.Title, &item.Icon, &isDB, &item.Position, &isFav, &item.UpdatedAt); err != nil {
			return nil, err
		}
		if parentID.Valid {
			item.ParentID = &parentID.String
		}
		if dbID.Valid {
			item.DatabaseID = &dbID.String
		}
		item.IsDatabase = isDB == 1
		item.IsFavorite = isFav == 1
		items = append(items, item)
	}
	if items == nil {
		items = []models.PageTreeItem{}
	}
	return items, nil
}

// ListAllSummaries returns all non-trashed pages (including database rows) for mentions and quick switcher.
func (s *PageService) ListAllSummaries() ([]models.PageTreeItem, error) {
	rows, err := s.store.ReadDB().Query(`
		SELECT id, parent_id, database_id, title, icon, is_database, position, is_favorite, updated_at
		FROM pages
		WHERE is_trashed = 0
		ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []models.PageTreeItem
	for rows.Next() {
		var item models.PageTreeItem
		var parentID, dbID sql.NullString
		var isDB, isFav int
		if err := rows.Scan(&item.ID, &parentID, &dbID, &item.Title, &item.Icon, &isDB, &item.Position, &isFav, &item.UpdatedAt); err != nil {
			return nil, err
		}
		if parentID.Valid {
			item.ParentID = &parentID.String
		}
		if dbID.Valid {
			item.DatabaseID = &dbID.String
		}
		item.IsDatabase = isDB == 1
		item.IsFavorite = isFav == 1
		items = append(items, item)
	}
	if items == nil {
		items = []models.PageTreeItem{}
	}
	return items, nil
}

func (s *PageService) UpdatePage(id string, in UpdatePageInput) (*models.Page, error) {
	if in.ContentJSON != nil {
		if err := validateContentJSON(*in.ContentJSON); err != nil {
			return nil, err
		}
	}
	// Fast pre-check before taking an auto-snapshot so stale writes do not pollute version history.
	if in.ExpectedUpdatedAt != nil {
		if expected := strings.TrimSpace(*in.ExpectedUpdatedAt); expected != "" {
			var currentUpdatedAt string
			err := s.store.DB().QueryRow(`SELECT updated_at FROM pages WHERE id = ?`, id).Scan(&currentUpdatedAt)
			if err != nil {
				return nil, err
			}
			if currentUpdatedAt != expected {
				return nil, &PageConflictError{CurrentUpdatedAt: currentUpdatedAt}
			}
		}
	}
	// Capture an auto snapshot before significant edits (debounced in VersionService)
	if in.ContentJSON != nil || in.Title != nil {
		if _, snapErr := s.versionSvc.SaveSnapshot(id, "auto", in.VersionNote); snapErr != nil && !errors.Is(snapErr, sql.ErrNoRows) {
			slog.Warn("failed to save auto page version snapshot", "page_id", id, "err", snapErr)
		}
	}

	tx, err := s.store.DB().Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	p, indexesDirty, err := s.updatePageTx(tx, id, in)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if indexesDirty {
		s.syncPageLinksPostCommit(p.ID, p.ContentJSON)
		s.notifyPageIndexed(p.ID)
	}
	return p, nil
}

func (s *PageService) updatePageTx(tx *sql.Tx, id string, in UpdatePageInput) (*models.Page, bool, error) {
	existing, err := s.getPageTx(tx, id)
	if err != nil {
		return nil, false, err
	}
	if in.ExpectedUpdatedAt != nil {
		if expected := strings.TrimSpace(*in.ExpectedUpdatedAt); expected != "" && existing.UpdatedAt != expected {
			return nil, false, &PageConflictError{CurrentUpdatedAt: existing.UpdatedAt}
		}
	}

	parentID := existing.ParentID
	if in.HasParentID {
		var normalizedParent *string
		if in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
			pid := strings.TrimSpace(*in.ParentID)
			normalizedParent = &pid
		}
		if err := s.validateMoveParentTx(tx, id, existing, normalizedParent); err != nil {
			return nil, false, err
		}
		parentID = normalizedParent
	}

	if in.ContentJSON != nil {
		if err := validateContentJSON(*in.ContentJSON); err != nil {
			return nil, false, err
		}
	}

	title := existing.Title
	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
		if title == "" {
			title = "无标题"
		}
	}
	icon := existing.Icon
	if in.Icon != nil {
		icon = *in.Icon
	}
	coverURL := existing.CoverURL
	if in.CoverURL != nil {
		coverURL = *in.CoverURL
	}
	contentRaw := existing.ContentJSON
	plainText := existing.PlainText
	contentChanged := false
	if in.ContentJSON != nil {
		contentRaw = *in.ContentJSON
		plainText = ExtractPlainText(contentRaw)
		contentChanged = true
	}
	summary := existing.Summary
	if in.Summary != nil {
		summary = *in.Summary
	}
	tags := existing.Tags
	if in.Tags != nil {
		tags = *in.Tags
	}
	if tags == nil {
		tags = []string{}
	}
	props := existing.Properties
	if in.Properties != nil {
		for k, v := range in.Properties {
			props[k] = v
		}
	}
	if existing.DatabaseID != nil && in.Title != nil {
		var schemaStr string
		if err := tx.QueryRow(`SELECT schema_json FROM databases WHERE id = ?`, *existing.DatabaseID).Scan(&schemaStr); err == nil {
			var schema []models.PropertySchema
			_ = json.Unmarshal([]byte(schemaStr), &schema)
			props[findTitlePropID(schema)] = title
		}
	}
	isFav := existing.IsFavorite
	if in.IsFavorite != nil {
		isFav = *in.IsFavorite
	}
	isFull := existing.IsFullWidth
	if in.IsFullWidth != nil {
		isFull = *in.IsFullWidth
	}

	tagsBytes, _ := json.Marshal(tags)
	propsBytes, _ := json.Marshal(props)
	now := time.Now().UTC().Format(utcNanoLayout)

	isFavInt := 0
	if isFav {
		isFavInt = 1
	}
	isFullInt := 0
	if isFull {
		isFullInt = 1
	}

	_, err = tx.Exec(`
		UPDATE pages SET
			parent_id = ?, title = ?, icon = ?, cover_url = ?,
			content_json = ?, plain_text = ?, summary = ?, tags_json = ?, properties_json = ?,
			is_favorite = ?, is_full_width = ?, updated_at = ?
		WHERE id = ?`,
		parentID, title, icon, coverURL,
		string(contentRaw), plainText, summary, string(tagsBytes), string(propsBytes),
		isFavInt, isFullInt, now, id)
	if err != nil {
		return nil, false, err
	}

	if existing.IsDatabase && (in.Title != nil || in.Icon != nil) {
		if _, err := tx.Exec(`UPDATE databases SET title = ?, icon = ?, updated_at = ? WHERE page_id = ? AND is_inline = 0`, title, icon, now, id); err != nil {
			return nil, false, err
		}
	}

	indexesDirty := contentChanged || in.Title != nil || in.Summary != nil || in.Tags != nil
	if indexesDirty {
		if err := s.syncPageFTSAndChunksTx(tx, id, title, plainText, summary, tags, contentRaw, now); err != nil {
			return nil, false, err
		}
	}

	updated, err := s.getPageTx(tx, id)
	if err != nil {
		return nil, false, err
	}
	return updated, indexesDirty, nil
}

func (s *PageService) validateMoveParentTx(tx *sql.Tx, id string, existing *models.Page, newParentID *string) error {
	if existing.IsTrashed {
		return errors.New("回收站中的页面无法移动")
	}
	if existing.DatabaseID != nil && newParentID != nil {
		return errors.New("数据库条目不支持移动到页面树")
	}
	if newParentID == nil {
		return nil
	}
	targetID := strings.TrimSpace(*newParentID)
	if targetID == id {
		return errors.New("cannot move a page inside itself")
	}
	parent, err := s.getPageTx(tx, targetID)
	if err != nil {
		return errors.New("目标父页面不存在")
	}
	if parent.IsTrashed {
		return errors.New("不能移动到已删除的页面下")
	}
	if parent.DatabaseID != nil {
		return errors.New("不能移动到数据库条目下")
	}
	if s.isDescendantTx(tx, targetID, id) {
		return errors.New("cannot move a page into its own descendant")
	}
	return nil
}

func (s *PageService) isDescendantTx(tx *sql.Tx, candidateID, ancestorID string) bool {
	curr := candidateID
	visited := map[string]bool{}
	for curr != "" {
		if curr == ancestorID {
			return true
		}
		if visited[curr] {
			break
		}
		visited[curr] = true
		var parent sql.NullString
		err := tx.QueryRow(`SELECT parent_id FROM pages WHERE id = ?`, curr).Scan(&parent)
		if err != nil || !parent.Valid {
			break
		}
		curr = parent.String
	}
	return false
}

func (s *PageService) validateMoveParent(id string, existing *models.Page, newParentID *string) error {
	if existing.IsTrashed {
		return errors.New("回收站中的页面无法移动")
	}
	if existing.DatabaseID != nil && newParentID != nil {
		return errors.New("数据库条目不支持移动到页面树")
	}
	if newParentID == nil {
		return nil
	}
	targetID := strings.TrimSpace(*newParentID)
	if targetID == id {
		return errors.New("cannot move a page inside itself")
	}
	parent, err := s.GetPage(targetID)
	if err != nil {
		return errors.New("目标父页面不存在")
	}
	if parent.IsTrashed {
		return errors.New("不能移动到已删除的页面下")
	}
	if parent.DatabaseID != nil {
		return errors.New("不能移动到数据库条目下")
	}
	if s.isDescendant(targetID, id) {
		return errors.New("cannot move a page into its own descendant")
	}
	return nil
}

func (s *PageService) MovePage(id string, newParentID *string, newPosition float64) error {
	existing, err := s.GetPage(id)
	if err != nil {
		return err
	}
	if existing.DatabaseID != nil {
		return errors.New("数据库条目不支持在页面树中移动")
	}
	var normalizedParent *string
	if newParentID != nil && strings.TrimSpace(*newParentID) != "" {
		pid := strings.TrimSpace(*newParentID)
		normalizedParent = &pid
	}
	if err := s.validateMoveParent(id, existing, normalizedParent); err != nil {
		return err
	}
	now := time.Now().UTC().Format(utcNanoLayout)
	_, err = s.store.DB().Exec(`UPDATE pages SET parent_id = ?, position = ?, updated_at = ? WHERE id = ?`,
		normalizedParent, newPosition, now, id)
	return err
}

func (s *PageService) isDescendant(candidateID, ancestorID string) bool {
	curr := candidateID
	visited := map[string]bool{}
	for curr != "" {
		if curr == ancestorID {
			return true
		}
		if visited[curr] {
			break
		}
		visited[curr] = true
		var parent sql.NullString
		err := s.store.DB().QueryRow(`SELECT parent_id FROM pages WHERE id = ?`, curr).Scan(&parent)
		if err != nil || !parent.Valid {
			break
		}
		curr = parent.String
	}
	return false
}

func (s *PageService) DuplicatePage(id string) (*models.Page, error) {
	orig, err := s.GetPage(id)
	if err != nil {
		return nil, err
	}
	if orig.IsTrashed {
		return nil, errors.New("无法复制回收站中的页面")
	}
	if orig.IsDatabase {
		return nil, errors.New("暂不支持直接复制多维数据库页面")
	}
	propsCopy := cloneMap(orig.Properties)
	if orig.DatabaseID != nil {
		// Clear relation properties on direct duplicate so one-sided orphan links are not created
		var schemaStr string
		if err := s.store.DB().QueryRow(`SELECT schema_json FROM databases WHERE id = ?`, *orig.DatabaseID).Scan(&schemaStr); err == nil {
			var schema []models.PropertySchema
			_ = json.Unmarshal([]byte(schemaStr), &schema)
			for _, prop := range schema {
				if prop.Type == "relation" {
					delete(propsCopy, prop.ID)
				}
			}
			propsCopy[findTitlePropID(schema)] = orig.Title + " (副本)"
		}
	}
	return s.CreatePage(CreatePageInput{
		ParentID:    orig.ParentID,
		DatabaseID:  orig.DatabaseID,
		Title:       orig.Title + " (副本)",
		Icon:        orig.Icon,
		CoverURL:    orig.CoverURL,
		ContentJSON: orig.ContentJSON,
		Summary:     orig.Summary,
		Tags:        orig.Tags,
		Properties:  propsCopy,
		IsFullWidth: orig.IsFullWidth,
	})
}

func (s *PageService) collectDatabaseAndRowIDs(pageIDs []string) []string {
	seen := make(map[string]bool, len(pageIDs))
	all := make([]string, 0, len(pageIDs))
	for _, pid := range pageIDs {
		if !seen[pid] {
			seen[pid] = true
			all = append(all, pid)
		}
	}

	conn := s.store.DB()
	for i := 0; i < len(all); i++ {
		pid := all[i]
		rows, err := conn.Query(`SELECT id FROM databases WHERE page_id = ?`, pid)
		if err != nil {
			continue
		}
		var dbIDs []string
		for rows.Next() {
			var did string
			if err := rows.Scan(&did); err == nil {
				dbIDs = append(dbIDs, did)
			}
		}
		_ = rows.Close()

		for _, did := range dbIDs {
			rRows, err := conn.Query(`SELECT id FROM pages WHERE database_id = ?`, did)
			if err != nil {
				continue
			}
			var rowIDs []string
			for rRows.Next() {
				var rid string
				if err := rRows.Scan(&rid); err == nil {
					rowIDs = append(rowIDs, rid)
				}
			}
			_ = rRows.Close()

			for _, rid := range rowIDs {
				if !seen[rid] {
					for _, subID := range s.collectSubtreeIDs(rid) {
						if !seen[subID] {
							seen[subID] = true
							all = append(all, subID)
						}
					}
				}
			}
		}
	}
	return all
}

func (s *PageService) SoftDelete(id string) error {
	root, err := s.GetPage(id)
	if err != nil {
		return err
	}
	if root.IsTrashed {
		return nil
	}

	now := time.Now().UTC().Format(utcNanoLayout)
	subtree := s.collectSubtreeIDs(id)
	allIDs := s.collectDatabaseAndRowIDs(subtree)

	tx, err := s.store.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var trashedRowTargets []deletedRowRef
	for _, pid := range allIDs {
		var dbID sql.NullString
		var isTrashed int
		if err := tx.QueryRow(`SELECT database_id, is_trashed FROM pages WHERE id = ?`, pid).Scan(&dbID, &isTrashed); err != nil {
			continue
		}
		if isTrashed == 0 && dbID.Valid && dbID.String != "" {
			trashedRowTargets = append(trashedRowTargets, deletedRowRef{rowID: pid, databaseID: dbID.String})
		}
		if _, err := tx.Exec(`UPDATE pages SET is_trashed = 1, trashed_at = ? WHERE id = ? AND is_trashed = 0`, now, pid); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM pages_fts WHERE page_id = ?`, pid); err != nil {
			return err
		}
	}

	if err := cleanupIncomingRelationsTx(tx, trashedRowTargets, now); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *PageService) collectSubtreeIDs(rootID string) []string {
	result := []string{rootID}
	queue := []string{rootID}
	seen := map[string]bool{rootID: true}

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		rows, err := s.store.DB().Query(`SELECT id FROM pages WHERE parent_id = ?`, curr)
		if err != nil {
			continue
		}
		for rows.Next() {
			var cid string
			if err := rows.Scan(&cid); err == nil && !seen[cid] {
				seen[cid] = true
				result = append(result, cid)
				queue = append(queue, cid)
			}
		}
		_ = rows.Close()
	}
	return result
}

func (s *PageService) ListTrash() ([]models.Page, error) {
	rows, err := s.store.DB().Query(`
		SELECT id, parent_id, database_id, title, icon, cover_url, is_database,
		       content_json, plain_text, summary, tags_json, properties_json,
		       position, is_favorite, is_full_width, is_trashed, trashed_at, created_at, updated_at
		FROM pages WHERE is_trashed = 1 ORDER BY trashed_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []models.Page
	for rows.Next() {
		p, err := scanPage(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *p)
	}
	if list == nil {
		list = []models.Page{}
	}
	return list, nil
}

func (s *PageService) RestorePage(id string) (*models.Page, error) {
	p, err := s.GetPage(id)
	if err != nil {
		return nil, err
	}
	if !p.IsTrashed {
		return p, nil
	}
	if p.DatabaseID != nil {
		var dbExists int
		var hostTrashed sql.NullInt64
		err := s.store.DB().QueryRow(`
			SELECT 1, p.is_trashed
			FROM databases d
			LEFT JOIN pages p ON p.id = d.page_id
			WHERE d.id = ?`, *p.DatabaseID).Scan(&dbExists, &hostTrashed)
		if err != nil {
			return nil, errors.New("关联的数据库已不存在，无法恢复条目")
		}
		if hostTrashed.Valid && hostTrashed.Int64 == 1 {
			return nil, errors.New("请先恢复所属的多维数据库，再恢复此条目")
		}
	}

	parentID := p.ParentID
	if parentID != nil {
		var parentTrashed int
		err := s.store.DB().QueryRow(`SELECT is_trashed FROM pages WHERE id = ?`, *parentID).Scan(&parentTrashed)
		if err != nil || parentTrashed == 1 {
			parentID = nil
		}
	}

	// Collect subtree descendants (and associated database rows) trashed in the same SoftDelete batch
	restoreIDs := []string{id}
	if p.TrashedAt != nil && *p.TrashedAt != "" {
		seen := map[string]bool{id: true}
		queue := []string{id}
		conn := s.store.DB()
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]

			childRows, err := conn.Query(`SELECT id FROM pages WHERE parent_id = ? AND is_trashed = 1 AND trashed_at = ?`, curr, *p.TrashedAt)
			if err == nil {
				var cids []string
				for childRows.Next() {
					var cid string
					if err := childRows.Scan(&cid); err == nil {
						cids = append(cids, cid)
					}
				}
				_ = childRows.Close()
				for _, cid := range cids {
					if !seen[cid] {
						seen[cid] = true
						restoreIDs = append(restoreIDs, cid)
						queue = append(queue, cid)
					}
				}
			}

			dbRows, err := conn.Query(`SELECT id FROM databases WHERE page_id = ?`, curr)
			if err == nil {
				var dbIDs []string
				for dbRows.Next() {
					var did string
					if err := dbRows.Scan(&did); err == nil {
						dbIDs = append(dbIDs, did)
					}
				}
				_ = dbRows.Close()
				for _, did := range dbIDs {
					rRows, err := conn.Query(`SELECT id FROM pages WHERE database_id = ? AND is_trashed = 1 AND trashed_at = ?`, did, *p.TrashedAt)
					if err == nil {
						var rids []string
						for rRows.Next() {
							var rid string
							if err := rRows.Scan(&rid); err == nil {
								rids = append(rids, rid)
							}
						}
						_ = rRows.Close()
						for _, rid := range rids {
							if !seen[rid] {
								seen[rid] = true
								restoreIDs = append(restoreIDs, rid)
								queue = append(queue, rid)
							}
						}
					}
				}
			}
		}
	}

	now := time.Now().UTC().Format(utcNanoLayout)
	tx, err := s.store.DB().Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE pages SET is_trashed = 0, trashed_at = NULL, parent_id = ?, updated_at = ? WHERE id = ?`,
		parentID, now, id); err != nil {
		return nil, err
	}
	for _, rid := range restoreIDs[1:] {
		if _, err := tx.Exec(`UPDATE pages SET is_trashed = 0, trashed_at = NULL, updated_at = ? WHERE id = ?`,
			now, rid); err != nil {
			return nil, err
		}
	}

	for _, rid := range restoreIDs {
		if err := resyncRestoredRowRelationsTx(tx, rid, now); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	for _, rid := range restoreIDs {
		if rp, err := s.GetPage(rid); err == nil {
			s.syncIndexes(rp.ID, rp.Title, rp.PlainText, rp.Summary, rp.Tags, rp.ContentJSON)
		}
	}

	return s.GetPage(id)
}

func (s *PageService) PermanentDelete(id string) error {
	if _, err := s.GetPage(id); err != nil {
		return err
	}

	subtree := s.collectSubtreeIDs(id)
	allIDs := s.collectDatabaseAndRowIDs(subtree)
	now := time.Now().UTC().Format(utcNanoLayout)

	tx, err := s.store.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var rowTargets []deletedRowRef
	for _, pid := range allIDs {
		var dbID sql.NullString
		if err := tx.QueryRow(`SELECT database_id FROM pages WHERE id = ?`, pid).Scan(&dbID); err == nil {
			if dbID.Valid && dbID.String != "" {
				rowTargets = append(rowTargets, deletedRowRef{rowID: pid, databaseID: dbID.String})
			}
		}
	}
	if err := cleanupIncomingRelationsTx(tx, rowTargets, now); err != nil {
		return err
	}

	// Delete in reverse order (leaves/rows first, parent/database pages last)
	for i := len(allIDs) - 1; i >= 0; i-- {
		pid := allIDs[i]
		if _, err := tx.Exec(`DELETE FROM pages_fts WHERE page_id = ?`, pid); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM pages WHERE id = ?`, pid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *PageService) RestoreVersion(pageID, versionID string) (*models.Page, error) {
	v, err := s.versionSvc.GetVersion(pageID, versionID)
	if err != nil {
		return nil, err
	}
	_, _ = s.versionSvc.SaveSnapshot(pageID, "manual", "恢复历史版本前自动备份")
	return s.UpdatePage(pageID, UpdatePageInput{
		Title:       &v.Title,
		ContentJSON: &v.ContentJSON,
		Properties:  v.Properties,
		VersionNote: "从历史版本恢复",
	})
}

func (s *PageService) notifyPageIndexed(pageID string) {
	if s.onPageIndexed != nil {
		s.onPageIndexed(pageID)
	}
}

func (s *PageService) syncPageLinksPostCommit(pageID string, contentRaw json.RawMessage) {
	if s.linkSvc != nil {
		if err := s.linkSvc.SyncPageLinks(pageID, contentRaw); err != nil {
			slog.Warn("failed to sync page links", "page_id", pageID, "err", err)
		}
	}
}

func (s *PageService) syncIndexes(pageID, title, plainText, summary string, tags []string, contentRaw json.RawMessage) {
	s.syncPageCoreIndexes(pageID, title, plainText, summary, tags, contentRaw)
	s.notifyPageIndexed(pageID)
}

func (s *PageService) syncPageCoreIndexes(pageID, title, plainText, summary string, tags []string, contentRaw json.RawMessage) {
	now := time.Now().UTC().Format(utcNanoLayout)
	tx, err := s.store.DB().Begin()
	if err != nil {
		slog.Warn("failed to begin transaction for page index sync", "page_id", pageID, "err", err)
	} else {
		if err := s.syncPageFTSAndChunksTx(tx, pageID, title, plainText, summary, tags, contentRaw, now); err != nil {
			_ = tx.Rollback()
			slog.Warn("failed to sync FTS and chunks", "page_id", pageID, "err", err)
		} else if err := tx.Commit(); err != nil {
			slog.Warn("failed to commit page index sync", "page_id", pageID, "err", err)
		}
	}
	s.syncPageLinksPostCommit(pageID, contentRaw)
}

func (s *PageService) syncPageFTSAndChunksTx(tx *sql.Tx, pageID, title, plainText, summary string, tags []string, contentRaw json.RawMessage, now string) error {
	tagsStr := strings.Join(tags, " ")

	if _, err := tx.Exec(`DELETE FROM pages_fts WHERE page_id = ?`, pageID); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO pages_fts (page_id, title_seg, content_seg, summary_seg, tags_seg)
		VALUES (?, ?, ?, ?, ?)`,
		pageID,
		db.SegmentCJK(title),
		db.SegmentCJK(plainText),
		db.SegmentCJK(summary),
		db.SegmentCJK(tagsStr),
	); err != nil {
		return err
	}

	return s.syncPageChunksTx(tx, pageID, title, contentRaw, now)
}

func (s *PageService) syncPageChunksTx(tx *sql.Tx, pageID, title string, contentRaw json.RawMessage, now string) error {
	chunks := ExtractChunks(title, contentRaw)

	// Load existing embeddings keyed by content so unchanged chunks keep their vectors
	existing := make(map[string]struct {
		blob  []byte
		dim   int
		model string
	})
	rows, err := tx.Query(`SELECT content, embedding_blob, embedding_dim, embedding_model FROM page_chunks WHERE page_id = ? AND embedding_dim > 0`, pageID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var content, model string
		var blob []byte
		var dim int
		if err := rows.Scan(&content, &blob, &dim, &model); err == nil && len(blob) > 0 {
			existing[content] = struct {
				blob  []byte
				dim   int
				model string
			}{blob: blob, dim: dim, model: model}
		}
	}
	_ = rows.Close()

	if _, err := tx.Exec(`DELETE FROM page_chunks WHERE page_id = ?`, pageID); err != nil {
		return err
	}
	for _, c := range chunks {
		var blob []byte
		var dim int
		var model string
		if hit, ok := existing[c.Content]; ok {
			blob = hit.blob
			dim = hit.dim
			model = hit.model
		}
		if _, err := tx.Exec(`
			INSERT INTO page_chunks (id, page_id, chunk_index, heading_path, content, embedding_blob, embedding_dim, embedding_model, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), pageID, c.ChunkIndex, c.HeadingPath, c.Content, blob, dim, model, now); err != nil {
			return err
		}
	}
	return nil
}

// ReindexFTS rebuilds pages_fts and page_chunks for all non-trashed pages.
func (s *PageService) ReindexAllFTS() error {
	rows, err := s.store.DB().Query(`SELECT id, title, plain_text, summary, tags_json, content_json FROM pages WHERE is_trashed = 0`)
	if err != nil {
		return err
	}
	type rowData struct {
		id, title, plain, summary, tagsStr, contentStr string
	}
	var list []rowData
	for rows.Next() {
		var r rowData
		if err := rows.Scan(&r.id, &r.title, &r.plain, &r.summary, &r.tagsStr, &r.contentStr); err == nil {
			list = append(list, r)
		}
	}
	_ = rows.Close()

	for _, r := range list {
		var tags []string
		_ = json.Unmarshal([]byte(r.tagsStr), &tags)
		s.syncPageCoreIndexes(r.id, r.title, r.plain, r.summary, tags, json.RawMessage(r.contentStr))
	}
	return nil
}

// SeedWelcomeWorkspace seeds initial starter documents and a sample multidimensional database if workspace is empty.
func (s *PageService) SeedWelcomeWorkspace(dbSvc *DatabaseService) {
	var count int
	if err := s.store.DB().QueryRow(`SELECT count(*) FROM pages`).Scan(&count); err != nil || count > 0 {
		return
	}

	welcomeContent := json.RawMessage(`{
		"type":"doc",
		"content":[
			{"type":"callout","attrs":{"icon":"✨","color":"blue"},"content":[{"type":"paragraph","content":[{"type":"text","text":"欢迎来到「我趣文档 Woqu」—— 你的私有化自托管知识库、多维数据库与 AI 写作中枢。"}]}]},
			{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"核心快捷键与用法"}]},
			{"type":"bulletList","content":[
				{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","marks":[{"type":"bold"}],"text":"输入 / "},{"type":"text","text":"打开斜杠命令面板：插入标题、柔色提示块、折叠块、多栏排版、代码块、Mermaid 图表、LaTeX 公式、或内嵌多维数据库。"}]}]},
				{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","marks":[{"type":"bold"}],"text":"输入 [[ "},{"type":"text","text":"搜索并链接其他页面，自动构建双向链接与知识图谱。"}]}]},
				{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","marks":[{"type":"bold"}],"text":"选中任意文字 "},{"type":"text","text":"唤起浮动工具栏，点击「AI 优化」即可进行流式润色、精简、扩写、翻译，并支持可视化 Diff 对比替换。"}]}]},
				{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","marks":[{"type":"bold"}],"text":"Cmd / Ctrl + K "},{"type":"text","text":"打开全局快捷检索，支持中文全文检索与语义混合搜索。"}]}]}
			]},
			{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"新手待办清单"}]},
			{"type":"taskList","content":[
				{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"完成工作区初始化与安全密码设置"}]}]},
				{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"前往右上角「设置 → AI 模型中心」配置 DeepSeek / OpenAI / Claude / Gemini 或本地 Ollama 模型"}]}]},
				{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"体验「项目任务看板」多维数据库的表格、看板、日历与画廊视图"}]}]}
			]},
			{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Mermaid 架构示例"}]},
			{"type":"codeBlock","attrs":{"language":"mermaid"},"content":[{"type":"text","text":"flowchart LR\n  A[笔记与文档] --> B[双向链接图谱]\n  A --> C[多维数据库]\n  B --> D[RAG 知识库问答]\n  C --> D"}]}
		]
	}`)

	welcomePage, err := s.CreatePage(CreatePageInput{
		Title:       "欢迎使用我趣文档",
		Icon:        "🚀",
		ContentJSON: welcomeContent,
		Summary:     "Woqu 自托管知识库快速入门指南，包含编辑器快捷键、双向链接、AI 写作与多维数据库引导。",
		Tags:        []string{"指南", "入门"},
		IsFullWidth: false,
	})
	if err == nil && welcomePage != nil {
		_, _ = s.versionSvc.SaveSnapshot(welcomePage.ID, "manual", "初始引导页快照")
	}

	if dbSvc != nil {
		sampleDB, err := dbSvc.CreateDatabase(CreateDatabaseInput{
			Title:       "项目任务看板",
			Icon:        "📋",
			Description: "多维数据库示例：支持表格、看板、日历、画廊四视图与公式自动计算",
			IsInline:    false,
		})
		if err == nil && sampleDB != nil {
			today := time.Now().Format("2006-01-02")
			tomorrow := time.Now().Add(24 * time.Hour).Format("2006-01-02")
			_, _ = dbSvc.CreateRow(sampleDB.ID, "配置 AI 模型密钥", map[string]any{
				"prop_status":   "进行中",
				"prop_tags":     []string{"AI", "重要"},
				"prop_date":     today,
				"prop_priority": "高",
			})
			_, _ = dbSvc.CreateRow(sampleDB.ID, "导入历史 Markdown 笔记", map[string]any{
				"prop_status":   "待处理",
				"prop_tags":     []string{"文档"},
				"prop_date":     tomorrow,
				"prop_priority": "中",
			})
			_, _ = dbSvc.CreateRow(sampleDB.ID, "测试多维数据库公式与关联", map[string]any{
				"prop_status":   "已完成",
				"prop_tags":     []string{"重要"},
				"prop_date":     today,
				"prop_priority": "高",
			})
		}
	}
}
