package services

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"sort"
	"strings"

	"woqu/backend/internal/db"
	"woqu/backend/internal/models"
)

// ErrEmbeddingNotConfigured is returned when embedding reindexing is requested without a configured embedding model.
var ErrEmbeddingNotConfigured = errors.New("embedding model not configured")

// EmbedFunc computes dense float32 embeddings for a batch of text chunks.
type EmbedFunc func(ctx context.Context, texts []string) (vectors [][]float32, model string, err error)

type SearchService struct {
	store   *db.Store
	embedFn EmbedFunc
}

func NewSearchService(store *db.Store) *SearchService {
	return &SearchService{store: store}
}

func (s *SearchService) SetEmbedFunc(fn EmbedFunc) {
	s.embedFn = fn
}

// searchPagesFTS performs FTS5 BM25 search with LIKE fallback (without embedding/vector calls).
func (s *SearchService) searchPagesFTS(q string, limit int) ([]string, map[string]int, map[string]string) {
	conn := s.store.ReadDB()
	ftsQuery := db.BuildFTSQuery(q)

	ftsOrder := make([]string, 0, limit)
	ftsRanks := make(map[string]int)
	pageSnippets := make(map[string]string)

	if ftsQuery != "" {
		rows, err := conn.Query(`
			SELECT p.id, p.plain_text, bm25(pages_fts, 10.0, 2.0, 4.0, 3.0) AS rank
			FROM pages_fts
			JOIN pages p ON p.id = pages_fts.page_id
			WHERE pages_fts MATCH ? AND p.is_trashed = 0
			ORDER BY rank ASC
			LIMIT ?`, ftsQuery, limit*2)
		if err == nil {
			idx := 1
			for rows.Next() {
				var pid, plain string
				var rank float64
				if err := rows.Scan(&pid, &plain, &rank); err == nil {
					if _, exists := ftsRanks[pid]; !exists {
						ftsRanks[pid] = idx
						ftsOrder = append(ftsOrder, pid)
						pageSnippets[pid] = makeExcerpt(plain, q, 140)
						idx++
					}
				}
			}
			_ = rows.Close()
		}
	}

	// Fallback LIKE match if FTS produced very few hits (e.g. partial ASCII substring)
	if len(ftsRanks) < limit {
		like := "%" + escapeSQLLike(q) + "%"
		rows, err := conn.Query(`
			SELECT id, plain_text FROM pages
			WHERE is_trashed = 0 AND (title LIKE ? ESCAPE '\' OR plain_text LIKE ? ESCAPE '\' OR summary LIKE ? ESCAPE '\')
			ORDER BY updated_at DESC LIMIT ?`, like, like, like, limit)
		if err == nil {
			idx := len(ftsRanks) + 1
			for rows.Next() {
				var pid, plain string
				if err := rows.Scan(&pid, &plain); err == nil {
					if _, exists := ftsRanks[pid]; !exists {
						ftsRanks[pid] = idx + 10
						ftsOrder = append(ftsOrder, pid)
						pageSnippets[pid] = makeExcerpt(plain, q, 140)
						idx++
					}
				}
			}
			_ = rows.Close()
		}
	}
	return ftsOrder, ftsRanks, pageSnippets
}

// SearchPages performs hybrid FTS5 BM25 + optional Vector RRF search over non-trashed pages.
func (s *SearchService) SearchPages(ctx context.Context, query string, limit int) ([]models.SearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []models.SearchResult{}, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	_, ftsRanks, pageSnippets := s.searchPagesFTS(q, limit)

	// Optional vector search via RRF if Embedding model is available
	vecRanks := make(map[string]int)
	if s.embedFn != nil {
		if qVecs, _, err := s.embedFn(ctx, []string{q}); err == nil && len(qVecs) == 1 && len(qVecs[0]) > 0 {
			qVec := qVecs[0]
			chunkHits := s.vectorSearchChunks(qVec, nil, limit*3)
			rankIdx := 1
			for _, hit := range chunkHits {
				if _, exists := vecRanks[hit.PageID]; !exists {
					vecRanks[hit.PageID] = rankIdx
					if _, hasSnip := pageSnippets[hit.PageID]; !hasSnip {
						pageSnippets[hit.PageID] = truncateRunes(hit.Content, 140)
					}
					rankIdx++
				}
			}
		}
	}

	// Reciprocal Rank Fusion (k = 60)
	const rrfK = 60.0
	scores := make(map[string]float64)
	for pid, r := range ftsRanks {
		scores[pid] += 1.0 / (rrfK + float64(r))
	}
	for pid, r := range vecRanks {
		scores[pid] += 1.0 / (rrfK + float64(r))
	}

	type scoredID struct {
		id    string
		score float64
	}
	var ordered []scoredID
	for pid, sc := range scores {
		ordered = append(ordered, scoredID{id: pid, score: sc})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].score == ordered[j].score {
			return ordered[i].id < ordered[j].id
		}
		return ordered[i].score > ordered[j].score
	})
	if len(ordered) > limit {
		ordered = ordered[:limit]
	}
	if len(ordered) == 0 {
		return []models.SearchResult{}, nil
	}

	// Batch-load page metadata in a single query to avoid N+1 lookups
	placeholders := make([]string, len(ordered))
	args := make([]any, len(ordered))
	for i, item := range ordered {
		placeholders[i] = "?"
		args[i] = item.id
	}
	type pageMeta struct {
		title, icon, updatedAt string
	}
	metaMap := make(map[string]pageMeta, len(ordered))
	rows, err := s.store.ReadDB().Query(
		`SELECT id, title, icon, updated_at FROM pages WHERE is_trashed = 0 AND id IN (`+strings.Join(placeholders, ",")+`)`,
		args...,
	)
	if err == nil {
		for rows.Next() {
			var id, title, icon, updatedAt string
			if err := rows.Scan(&id, &title, &icon, &updatedAt); err == nil {
				metaMap[id] = pageMeta{title: title, icon: icon, updatedAt: updatedAt}
			}
		}
		_ = rows.Close()
	}

	results := make([]models.SearchResult, 0, len(ordered))
	for _, item := range ordered {
		meta, ok := metaMap[item.id]
		if !ok {
			continue
		}
		results = append(results, models.SearchResult{
			PageID:    item.id,
			Title:     meta.title,
			Icon:      meta.icon,
			Snippet:   pageSnippets[item.id],
			Score:     item.score,
			UpdatedAt: meta.updatedAt,
		})
	}
	return results, nil
}

type chunkHit struct {
	ChunkID     string
	PageID      string
	PageTitle   string
	PageIcon    string
	HeadingPath string
	Content     string
	Score       float64
}

// SearchChunks retrieves top-K heading chunks for RAG prompts within the chosen scope.
func (s *SearchService) SearchChunks(ctx context.Context, query, scopeType, scopeTargetID string, topK int) ([]models.Citation, error) {
	if topK <= 0 {
		topK = 6
	}
	conn := s.store.ReadDB()

	var allowedPages map[string]bool
	if scopeType == "current_page" && scopeTargetID != "" {
		allowedPages = map[string]bool{scopeTargetID: true}
	} else if scopeType == "folder" && scopeTargetID != "" {
		allowedPages = map[string]bool{scopeTargetID: true}
		queue := []string{scopeTargetID}
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]
			rows, err := conn.Query(`SELECT id FROM pages WHERE parent_id = ? AND is_trashed = 0`, curr)
			if err == nil {
				for rows.Next() {
					var cid string
					if err := rows.Scan(&cid); err == nil && !allowedPages[cid] {
						allowedPages[cid] = true
						queue = append(queue, cid)
					}
				}
				_ = rows.Close()
			}
		}
	}

	// If scoped directly to a single page, return all chunks if few, or rank all of the page's chunks by query relevance
	if scopeType == "current_page" && scopeTargetID != "" {
		rows, err := conn.Query(`
			SELECT c.id, c.page_id, p.title, p.icon, c.heading_path, c.content, c.embedding_blob, c.chunk_index
			FROM page_chunks c
			JOIN pages p ON p.id = c.page_id
			WHERE c.page_id = ? AND p.is_trashed = 0
			ORDER BY c.chunk_index ASC`, scopeTargetID)
		if err == nil {
			type pageChunkRow struct {
				id, pageID, title, icon, heading, content string
				blob                                      []byte
				index                                     int
			}
			var all []pageChunkRow
			for rows.Next() {
				var r pageChunkRow
				if err := rows.Scan(&r.id, &r.pageID, &r.title, &r.icon, &r.heading, &r.content, &r.blob, &r.index); err == nil {
					all = append(all, r)
				}
			}
			_ = rows.Close()

			if len(all) > 0 {
				if len(all) <= topK || strings.TrimSpace(query) == "" {
					limit := len(all)
					if limit > topK {
						limit = topK
					}
					citations := make([]models.Citation, 0, limit)
					for i := 0; i < limit; i++ {
						r := all[i]
						citations = append(citations, models.Citation{
							Index:       i + 1,
							PageID:      r.pageID,
							PageTitle:   r.title,
							PageIcon:    r.icon,
							HeadingPath: r.heading,
							Snippet:     r.content,
							Score:       1.0,
						})
					}
					return citations, nil
				}

				var qVec []float32
				if s.embedFn != nil {
					if qVecs, _, embErr := s.embedFn(ctx, []string{query}); embErr == nil && len(qVecs) == 1 && len(qVecs[0]) > 0 {
						qVec = qVecs[0]
					}
				}
				qTokens := strings.Fields(strings.ToLower(db.SegmentCJK(query)))
				type scoredChunk struct {
					row   pageChunkRow
					score float64
				}
				scored := make([]scoredChunk, 0, len(all))
				for _, r := range all {
					var sc float64
					if len(qTokens) > 0 {
						lowerContent := strings.ToLower(db.SegmentCJK(r.heading + " " + r.content))
						matched := 0
						for _, tok := range qTokens {
							if strings.Contains(lowerContent, tok) {
								matched++
							}
						}
						sc += float64(matched) / float64(len(qTokens))
					}
					if len(qVec) > 0 && len(r.blob) > 0 {
						vec := DecodeFloat32Vector(r.blob)
						if sim := CosineSimilarity(qVec, vec); sim > 0 {
							sc += sim
						}
					}
					scored = append(scored, scoredChunk{row: r, score: sc})
				}
				sort.Slice(scored, func(i, j int) bool {
					if scored[i].score == scored[j].score {
						return scored[i].row.index < scored[j].row.index
					}
					return scored[i].score > scored[j].score
				})
				if len(scored) > topK {
					scored = scored[:topK]
				}
				citations := make([]models.Citation, 0, len(scored))
				for i, item := range scored {
					citations = append(citations, models.Citation{
						Index:       i + 1,
						PageID:      item.row.pageID,
						PageTitle:   item.row.title,
						PageIcon:    item.row.icon,
						HeadingPath: item.row.heading,
						Snippet:     item.row.content,
						Score:       item.score,
					})
				}
				return citations, nil
			}
		}
	}

	// 1. FTS page candidates -> batch-load chunks (no redundant embedding call here)
	ftsHits := make(map[string]chunkHit)
	candidateLimit := topK * 2
	if allowedPages != nil && candidateLimit < 50 {
		candidateLimit = 50
	}
	trimmedQuery := strings.TrimSpace(query)
	var candidatePageIDs []string
	if trimmedQuery != "" {
		candidatePageIDs, _, _ = s.searchPagesFTS(trimmedQuery, candidateLimit)
		if len(candidatePageIDs) == 0 {
			if orQuery := buildFTSOrQuery(trimmedQuery); orQuery != "" {
				rows, err := conn.Query(`
					SELECT p.id, bm25(pages_fts, 10.0, 2.0, 4.0, 3.0) AS rank
					FROM pages_fts
					JOIN pages p ON p.id = pages_fts.page_id
					WHERE pages_fts MATCH ? AND p.is_trashed = 0
					ORDER BY rank ASC
					LIMIT ?`, orQuery, candidateLimit*2)
				if err == nil {
					for rows.Next() {
						var pid string
						var rank float64
						if err := rows.Scan(&pid, &rank); err == nil {
							candidatePageIDs = append(candidatePageIDs, pid)
						}
					}
					_ = rows.Close()
				}
			}
		}
	}

	filteredPages := make([]string, 0, len(candidatePageIDs))
	pageRank := make(map[string]int, len(candidatePageIDs))
	for _, pid := range candidatePageIDs {
		if allowedPages != nil && !allowedPages[pid] {
			continue
		}
		if _, dup := pageRank[pid]; dup {
			continue
		}
		pageRank[pid] = len(filteredPages)
		filteredPages = append(filteredPages, pid)
	}

	if len(filteredPages) > 0 {
		placeholders := make([]string, len(filteredPages))
		args := make([]any, len(filteredPages))
		for i, pid := range filteredPages {
			placeholders[i] = "?"
			args[i] = pid
		}
		rows, err := conn.Query(
			`SELECT c.id, c.page_id, p.title, p.icon, c.heading_path, c.content
			 FROM page_chunks c
			 JOIN pages p ON p.id = c.page_id
			 WHERE p.is_trashed = 0 AND c.page_id IN (`+strings.Join(placeholders, ",")+`)
			 ORDER BY c.page_id ASC, c.chunk_index ASC`,
			args...,
		)
		if err == nil {
			perPageCount := make(map[string]int, len(filteredPages))
			for rows.Next() {
				var h chunkHit
				if err := rows.Scan(&h.ChunkID, &h.PageID, &h.PageTitle, &h.PageIcon, &h.HeadingPath, &h.Content); err == nil {
					if perPageCount[h.PageID] >= 2 {
						continue
					}
					perPageCount[h.PageID]++
					rank := pageRank[h.PageID]
					h.Score = 1.0 / float64(60+rank+1)
					ftsHits[h.ChunkID] = h
				}
			}
			_ = rows.Close()
		}
	}

	// 2. Vector similarity candidates (computed ONCE for the query)
	vecScores := make(map[string]float64)
	allChunks := make(map[string]chunkHit, len(ftsHits))
	for id, h := range ftsHits {
		allChunks[id] = h
	}
	if s.embedFn != nil && trimmedQuery != "" {
		if qVecs, _, err := s.embedFn(ctx, []string{trimmedQuery}); err == nil && len(qVecs) == 1 && len(qVecs[0]) > 0 {
			vHits := s.vectorSearchChunks(qVecs[0], allowedPages, topK*2)
			for rank, h := range vHits {
				vecScores[h.ChunkID] = 1.0 / float64(60+rank+1)
				if _, ok := allChunks[h.ChunkID]; !ok {
					allChunks[h.ChunkID] = h
				}
			}
		}
	}

	type combined struct {
		hit   chunkHit
		score float64
	}
	var ranked []combined
	for id, h := range allChunks {
		total := vecScores[id]
		if fh, ok := ftsHits[id]; ok {
			total += fh.Score
		}
		h.Score = total
		ranked = append(ranked, combined{hit: h, score: total})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score == ranked[j].score {
			return ranked[i].hit.ChunkID < ranked[j].hit.ChunkID
		}
		return ranked[i].score > ranked[j].score
	})
	if len(ranked) > topK {
		ranked = ranked[:topK]
	}

	citations := make([]models.Citation, 0, len(ranked))
	for i, item := range ranked {
		citations = append(citations, models.Citation{
			Index:       i + 1,
			PageID:      item.hit.PageID,
			PageTitle:   item.hit.PageTitle,
			PageIcon:    item.hit.PageIcon,
			HeadingPath: item.hit.HeadingPath,
			Snippet:     item.hit.Content,
			Score:       item.score,
		})
	}
	return citations, nil
}

func (s *SearchService) vectorSearchChunks(queryVec []float32, allowedPages map[string]bool, topK int) []chunkHit {
	rows, err := s.store.ReadDB().Query(`
		SELECT c.id, c.page_id, p.title, p.icon, c.heading_path, c.content, c.embedding_blob, c.embedding_dim
		FROM page_chunks c
		JOIN pages p ON p.id = c.page_id
		WHERE p.is_trashed = 0 AND c.embedding_dim = ?`, len(queryVec))
	if err != nil {
		return nil
	}
	defer rows.Close()

	var hits []chunkHit
	for rows.Next() {
		var h chunkHit
		var blob []byte
		var dim int
		if err := rows.Scan(&h.ChunkID, &h.PageID, &h.PageTitle, &h.PageIcon, &h.HeadingPath, &h.Content, &blob, &dim); err != nil {
			continue
		}
		if allowedPages != nil && !allowedPages[h.PageID] {
			continue
		}
		vec := DecodeFloat32Vector(blob)
		if len(vec) != len(queryVec) {
			continue
		}
		sim := CosineSimilarity(queryVec, vec)
		if sim > 0.1 {
			h.Score = sim
			hits = append(hits, h)
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].Score > hits[j].Score
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

// IndexPageEmbeddings computes and persists vector embeddings for chunks of pageID missing vectors.
func (s *SearchService) IndexPageEmbeddings(ctx context.Context, pageID string) error {
	if s.embedFn == nil {
		return nil
	}
	rows, err := s.store.DB().Query(`SELECT id, content FROM page_chunks WHERE page_id = ? AND embedding_dim = 0 ORDER BY chunk_index`, pageID)
	if err != nil {
		return err
	}
	type item struct {
		id      string
		content string
	}
	var pending []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.content); err == nil && strings.TrimSpace(it.content) != "" {
			pending = append(pending, it)
		}
	}
	_ = rows.Close()
	if len(pending) == 0 {
		return nil
	}

	texts := make([]string, len(pending))
	for i, it := range pending {
		texts[i] = it.content
	}
	vecs, modelName, err := s.embedFn(ctx, texts)
	if err != nil || len(vecs) != len(pending) {
		return err
	}
	for i, it := range pending {
		blob := EncodeFloat32Vector(vecs[i])
		_, _ = s.store.DB().Exec(`
			UPDATE page_chunks SET embedding_blob = ?, embedding_dim = ?, embedding_model = ? WHERE id = ?`,
			blob, len(vecs[i]), modelName, it.id)
	}
	return nil
}

// ReindexAllEmbeddings clears cached vectors and recomputes embeddings across all non-trashed pages.
func (s *SearchService) ReindexAllEmbeddings(ctx context.Context) (int, error) {
	if s.embedFn == nil {
		return 0, ErrEmbeddingNotConfigured
	}
	// Verify embedding model is configured before querying/mutating chunks
	if _, _, err := s.embedFn(ctx, []string{}); err != nil {
		return 0, err
	}

	rows, err := s.store.DB().Query(`
		SELECT c.id, c.content
		FROM page_chunks c
		JOIN pages p ON p.id = c.page_id
		WHERE p.is_trashed = 0`)
	if err != nil {
		return 0, err
	}
	type item struct {
		id      string
		content string
	}
	var all []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.content); err == nil && strings.TrimSpace(it.content) != "" {
			all = append(all, it)
		}
	}
	_ = rows.Close()

	type computedVec struct {
		id    string
		blob  []byte
		dim   int
		model string
	}
	computed := make([]computedVec, 0, len(all))
	const batchSize = 16
	for i := 0; i < len(all); i += batchSize {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		end := i + batchSize
		if end > len(all) {
			end = len(all)
		}
		batch := all[i:end]
		texts := make([]string, len(batch))
		for j, it := range batch {
			texts[j] = it.content
		}
		vecs, modelName, err := s.embedFn(ctx, texts)
		if err != nil {
			return 0, err
		}
		for j, it := range batch {
			if j < len(vecs) {
				computed = append(computed, computedVec{
					id:    it.id,
					blob:  EncodeFloat32Vector(vecs[j]),
					dim:   len(vecs[j]),
					model: modelName,
				})
			}
		}
	}

	// Atomically clear stale embeddings and apply newly computed vectors so mixed dimensions cannot linger
	tx, err := s.store.DB().Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE page_chunks SET embedding_blob = NULL, embedding_dim = 0, embedding_model = ''`); err != nil {
		return 0, err
	}
	for _, cv := range computed {
		if _, err := tx.Exec(`
			UPDATE page_chunks SET embedding_blob = ?, embedding_dim = ?, embedding_model = ? WHERE id = ?`,
			cv.blob, cv.dim, cv.model, cv.id); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(computed), nil
}

func EncodeFloat32Vector(vec []float32) []byte {
	buf := make([]byte, len(vec)*4)
	for i, v := range vec {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	return buf
}

func DecodeFloat32Vector(blob []byte) []float32 {
	if len(blob)%4 != 0 || len(blob) == 0 {
		return nil
	}
	vec := make([]float32, len(blob)/4)
	for i := range vec {
		vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	return vec
}

func CosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		va := float64(a[i])
		vb := float64(b[i])
		if math.IsNaN(va) || math.IsInf(va, 0) || math.IsNaN(vb) || math.IsInf(vb, 0) {
			return 0
		}
		dot += va * vb
		normA += va * va
		normB += vb * vb
	}
	denom := math.Sqrt(normA) * math.Sqrt(normB)
	if denom == 0 || math.IsNaN(denom) || math.IsInf(denom, 0) {
		return 0
	}
	res := dot / denom
	if math.IsNaN(res) || math.IsInf(res, 0) {
		return 0
	}
	return res
}

func escapeSQLLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func makeExcerpt(plain, query string, maxRunes int) string {
	if plain == "" {
		return ""
	}
	trimmedQuery := strings.TrimSpace(query)
	if trimmedQuery == "" {
		return truncateRunes(plain, maxRunes)
	}
	runes := []rune(plain)
	lowerQuery := strings.ToLower(trimmedQuery)

	// Map every byte offset of the lowercased string back to its original rune index in plain,
	// avoiding panics or mid-rune slicing when Unicode case folding changes byte length (e.g., U+0130 'İ').
	var lowerBuf strings.Builder
	lowerBuf.Grow(len(plain))
	byteToRune := make([]int, 0, len(plain))
	for rIdx, r := range runes {
		lr := strings.ToLower(string(r))
		lowerBuf.WriteString(lr)
		for i := 0; i < len(lr); i++ {
			byteToRune = append(byteToRune, rIdx)
		}
	}

	byteIdx := strings.Index(lowerBuf.String(), lowerQuery)
	if byteIdx < 0 || byteIdx >= len(byteToRune) {
		return truncateRunes(plain, maxRunes)
	}
	runeStart := byteToRune[byteIdx]
	start := runeStart - 30
	if start < 0 {
		start = 0
	}
	end := start + maxRunes
	if end > len(runes) {
		end = len(runes)
	}
	out := string(runes[start:end])
	if start > 0 {
		out = "..." + out
	}
	if end < len(runes) {
		out += "..."
	}
	return out
}

func truncateRunes(s string, max int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "..."
}

func buildFTSOrQuery(raw string) string {
	andQuery := db.BuildFTSQuery(raw)
	if andQuery == "" {
		return ""
	}
	fields := strings.Fields(andQuery)
	seen := make(map[string]struct{}, len(fields))
	terms := make([]string, 0, 12)
	for _, f := range fields {
		if _, exists := seen[f]; exists {
			continue
		}
		seen[f] = struct{}{}
		terms = append(terms, f)
		if len(terms) >= 12 {
			break
		}
	}
	return strings.Join(terms, " OR ")
}
