package services

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	"woqu/backend/internal/models"
)

const (
	maxNotionZipEntryBytes int64 = 32 << 20
	maxNotionZipTotalBytes int64 = 256 << 20
)

type IOService struct {
	pageSvc  *PageService
	dbSvc    *DatabaseService
	assetSvc *AssetService
}

func NewIOService(pageSvc *PageService, dbSvc *DatabaseService, assetSvc *AssetService) *IOService {
	return &IOService{
		pageSvc:  pageSvc,
		dbSvc:    dbSvc,
		assetSvc: assetSvc,
	}
}

type ImportedFile struct {
	Filename string
	Content  string
}

type ImportSummary struct {
	PagesCreated     int      `json:"pages_created"`
	DatabasesCreated int      `json:"databases_created"`
	AssetsImported   int      `json:"assets_imported"`
	PageIDs          []string `json:"page_ids"`
	Errors           []string `json:"errors,omitempty"`
}

func (s *IOService) ExportPageMarkdown(pageID string) (string, string, error) {
	p, err := s.pageSvc.GetPage(pageID)
	if err != nil {
		return "", "", err
	}
	var b strings.Builder
	if p.Summary != "" || len(p.Tags) > 0 {
		b.WriteString("---\n")
		b.WriteString("title: " + p.Title + "\n")
		if len(p.Tags) > 0 {
			b.WriteString("tags: [" + strings.Join(p.Tags, ", ") + "]\n")
		}
		if p.Summary != "" {
			b.WriteString("summary: " + strings.ReplaceAll(p.Summary, "\n", " ") + "\n")
		}
		b.WriteString("---\n\n")
	}
	b.WriteString(TipTapToMarkdown(p.Title, p.ContentJSON))

	// If standalone database page, also export rows as a Markdown table
	if p.IsDatabase {
		if dbMeta, err := s.dbSvc.GetDatabaseByPageID(p.ID); err == nil {
			if rows, err := s.dbSvc.ListRows(dbMeta.ID); err == nil && len(dbMeta.Schema) > 0 {
				b.WriteString("\n## 数据表内容\n\n| ")
				for _, col := range dbMeta.Schema {
					b.WriteString(col.Name + " | ")
				}
				b.WriteString("\n| ")
				for range dbMeta.Schema {
					b.WriteString("--- | ")
				}
				b.WriteString("\n")
				for _, r := range rows {
					b.WriteString("| ")
					for _, col := range dbMeta.Schema {
						val := r.Properties[col.ID]
						if col.Type == "title" && (val == nil || val == "") {
							val = r.Title
						}
						cell := strings.ReplaceAll(fmt.Sprint(val), "|", "\\|")
						if val == nil {
							cell = ""
						}
						b.WriteString(cell + " | ")
					}
					b.WriteString("\n")
				}
			}
		}
	}

	filename := sanitizeFilename(p.Title) + ".md"
	return filename, b.String(), nil
}

func (s *IOService) ExportPageHTML(pageID string) (string, string, error) {
	p, err := s.pageSvc.GetPage(pageID)
	if err != nil {
		return "", "", err
	}
	root, _ := ParseTipTapDoc(p.ContentJSON)
	var bodyBuf strings.Builder
	for _, n := range root.Content {
		bodyBuf.WriteString(nodeToHTML(n))
	}

	escapedTitle := html.EscapeString(p.Title)
	docHTML := fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8" />
<meta name="viewport" content="width=device-width, initial-scale=1.0" />
<title>%s</title>
<style>
  body { font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif; color: #1f2329; background: #ffffff; line-height: 1.75; margin: 0; padding: 48px 20px; }
  main { max-width: 820px; margin: 0 auto; }
  h1.doc-title { font-size: 2.2rem; margin: 0 0 1.2rem; line-height: 1.3; }
  h1, h2, h3 { margin-top: 1.6em; margin-bottom: 0.6em; font-weight: 600; }
  p { margin: 0.7em 0; }
  blockquote { border-left: 4px solid #3b82f6; margin: 1em 0; padding: 0.4em 1em; background: #f8fafc; color: #475569; }
  .callout { display: flex; gap: 10px; padding: 14px 16px; border-radius: 8px; background: #eff6ff; border: 1px solid #dbeafe; margin: 1em 0; }
  pre { background: #1e293b; color: #f8fafc; padding: 14px 16px; border-radius: 8px; overflow-x: auto; font-size: 0.9em; }
  code { background: #f1f5f9; padding: 2px 5px; border-radius: 4px; font-family: ui-monospace, monospace; font-size: 0.9em; }
  pre code { background: none; padding: 0; color: inherit; }
  table { border-collapse: collapse; width: 100%%; margin: 1em 0; }
  th, td { border: 1px solid #cbd5e1; padding: 8px 12px; text-align: left; }
  th { background: #f8fafc; font-weight: 600; }
  img { max-width: 100%%; border-radius: 8px; }
  hr { border: none; border-top: 1px solid #e2e8f0; margin: 1.8em 0; }
  .math-block { background: #f8fafc; border: 1px solid #e2e8f0; border-radius: 8px; padding: 12px 16px; margin: 1em 0; overflow-x: auto; font-family: ui-monospace, monospace; text-align: center; }
  .columns { display: flex; gap: 20px; margin: 1em 0; align-items: flex-start; }
  .column { flex: 1 1 0; min-width: 0; }
</style>
</head>
<body>
<main>
  <h1 class="doc-title">%s %s</h1>
  %s
</main>
</body>
</html>`, escapedTitle, html.EscapeString(p.Icon), escapedTitle, bodyBuf.String())

	return sanitizeFilename(p.Title) + ".html", docHTML, nil
}

func nodeToHTML(n TipTapNode) string {
	switch n.Type {
	case "paragraph":
		return "<p>" + inlineToHTML(n.Content) + "</p>\n"
	case "heading":
		lvl := 2
		if l, ok := n.Attrs["level"].(float64); ok && l >= 1 && l <= 6 {
			lvl = int(l)
		}
		return fmt.Sprintf("<h%d>%s</h%d>\n", lvl, inlineToHTML(n.Content), lvl)
	case "bulletList":
		var b strings.Builder
		b.WriteString("<ul>\n")
		for _, item := range n.Content {
			b.WriteString("<li>" + childrenToHTML(item.Content) + "</li>\n")
		}
		b.WriteString("</ul>\n")
		return b.String()
	case "orderedList":
		var b strings.Builder
		b.WriteString("<ol>\n")
		for _, item := range n.Content {
			b.WriteString("<li>" + childrenToHTML(item.Content) + "</li>\n")
		}
		b.WriteString("</ol>\n")
		return b.String()
	case "taskList":
		var b strings.Builder
		b.WriteString("<ul style=\"list-style:none;padding-left:6px;\">\n")
		for _, item := range n.Content {
			checked, _ := item.Attrs["checked"].(bool)
			mark := "☐"
			if checked {
				mark = "☑"
			}
			b.WriteString("<li>" + mark + " " + childrenToHTML(item.Content) + "</li>\n")
		}
		b.WriteString("</ul>\n")
		return b.String()
	case "blockquote":
		return "<blockquote>" + childrenToHTML(n.Content) + "</blockquote>\n"
	case "callout":
		icon := html.EscapeString(getStrAttr(n.Attrs, "icon"))
		return fmt.Sprintf("<div class=\"callout\"><span>%s</span><div>%s</div></div>\n", icon, childrenToHTML(n.Content))
	case "toggle":
		return fmt.Sprintf("<details><summary>%s</summary>%s</details>\n", html.EscapeString(getStrAttr(n.Attrs, "summary")), childrenToHTML(n.Content))
	case "codeBlock":
		return "<pre><code>" + html.EscapeString(collectTipTapText(n.Content)) + "</code></pre>\n"
	case "mathBlock":
		return fmt.Sprintf("<div class=\"math-block\"><code>%s</code></div>\n", html.EscapeString(getStrAttr(n.Attrs, "latex")))
	case "columns":
		return "<div class=\"columns\">\n" + childrenToHTML(n.Content) + "</div>\n"
	case "column":
		return "<div class=\"column\">\n" + childrenToHTML(n.Content) + "</div>\n"
	case "horizontalRule":
		return "<hr />\n"
	case "image":
		src := SanitizeSafeURL(getStrAttr(n.Attrs, "src"), true)
		if src == "" {
			return ""
		}
		return fmt.Sprintf("<p><img src=\"%s\" alt=\"%s\" /></p>\n", html.EscapeString(src), html.EscapeString(getStrAttr(n.Attrs, "alt")))
	case "bookmark":
		rawURL := SanitizeSafeURL(getStrAttr(n.Attrs, "url"), false)
		t := html.EscapeString(getStrAttr(n.Attrs, "title"))
		if rawURL == "" {
			return fmt.Sprintf("<p>🔗 %s</p>\n", t)
		}
		return fmt.Sprintf("<p><a href=\"%s\">🔗 %s</a></p>\n", html.EscapeString(rawURL), t)
	case "fileBlock":
		rawURL := SanitizeSafeURL(getStrAttr(n.Attrs, "url"), false)
		name := html.EscapeString(getStrAttr(n.Attrs, "name", "filename"))
		if rawURL == "" {
			return fmt.Sprintf("<p>📎 %s</p>\n", name)
		}
		return fmt.Sprintf("<p><a href=\"%s\">📎 %s</a></p>\n", html.EscapeString(rawURL), name)
	case "table":
		var b strings.Builder
		b.WriteString("<table>\n")
		for _, row := range n.Content {
			b.WriteString("<tr>")
			for _, cell := range row.Content {
				tag := "td"
				if cell.Type == "tableHeader" {
					tag = "th"
				}
				b.WriteString("<" + tag + ">" + childrenToHTML(cell.Content) + "</" + tag + ">")
			}
			b.WriteString("</tr>\n")
		}
		b.WriteString("</table>\n")
		return b.String()
	}
	return childrenToHTML(n.Content)
}

func childrenToHTML(nodes []TipTapNode) string {
	var b strings.Builder
	for _, n := range nodes {
		b.WriteString(nodeToHTML(n))
	}
	return b.String()
}

func inlineToHTML(nodes []TipTapNode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			txt := html.EscapeString(n.Text)
			for _, m := range n.Marks {
				switch m.Type {
				case "bold":
					txt = "<strong>" + txt + "</strong>"
				case "italic":
					txt = "<em>" + txt + "</em>"
				case "strike":
					txt = "<del>" + txt + "</del>"
				case "underline":
					txt = "<u>" + txt + "</u>"
				case "code":
					txt = "<code>" + txt + "</code>"
				case "link":
					if href := SanitizeSafeURL(getStrAttr(m.Attrs, "href"), false); href != "" {
						txt = fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(href), txt)
					}
				}
			}
			b.WriteString(txt)
		case "hardBreak":
			b.WriteString("<br />")
		case "pageMention":
			b.WriteString("<span>[[" + html.EscapeString(getStrAttr(n.Attrs, "label", "title")) + "]]</span>")
		case "mathInline":
			b.WriteString("<code>" + html.EscapeString(getStrAttr(n.Attrs, "latex")) + "</code>")
		}
	}
	return b.String()
}

type markdownFrontmatter struct {
	Title   string
	Summary string
	Tags    []string
}

func parseYAMLFrontmatter(content string) (markdownFrontmatter, string) {
	var fm markdownFrontmatter
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return fm, content
	}
	rest := normalized[len("---\n"):]
	lines := strings.Split(rest, "\n")
	endIdx := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t == "---" || t == "..." {
			endIdx = i
			break
		}
	}
	if endIdx < 0 {
		return fm, content
	}

	fmLines := lines[:endIdx]
	body := strings.TrimLeft(strings.Join(lines[endIdx+1:], "\n"), "\n")

	unquote := func(v string) string {
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			return v[1 : len(v)-1]
		}
		return v
	}

	inTagsList := false
	for _, rawLine := range fmLines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if inTagsList && strings.HasPrefix(trimmed, "- ") {
			tag := unquote(strings.TrimPrefix(trimmed, "- "))
			if tag != "" {
				fm.Tags = append(fm.Tags, tag)
			}
			continue
		}
		inTagsList = false
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(trimmed[:colon]))
		val := strings.TrimSpace(trimmed[colon+1:])
		switch key {
		case "title":
			fm.Title = unquote(val)
		case "summary", "description":
			fm.Summary = unquote(val)
		case "tags":
			if val == "" {
				inTagsList = true
			} else if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
				inner := strings.TrimSpace(val[1 : len(val)-1])
				if inner != "" {
					for _, part := range strings.Split(inner, ",") {
						tag := unquote(part)
						if tag != "" {
							fm.Tags = append(fm.Tags, tag)
						}
					}
				}
			} else {
				for _, part := range strings.Split(val, ",") {
					tag := unquote(part)
					if tag != "" {
						fm.Tags = append(fm.Tags, tag)
					}
				}
			}
		}
	}
	return fm, body
}

func (s *IOService) ImportMarkdownFiles(files []ImportedFile, parentID *string) (*ImportSummary, error) {
	summary := &ImportSummary{PageIDs: []string{}}
	for _, f := range files {
		title := strings.TrimSuffix(path.Base(strings.ReplaceAll(f.Filename, "\\", "/")), ".md")
		title = strings.TrimSuffix(title, ".markdown")
		if strings.TrimSpace(title) == "" {
			title = "导入文档"
		}
		content := strings.TrimSpace(strings.TrimPrefix(f.Content, "\ufeff"))
		fm, body := parseYAMLFrontmatter(content)
		if fm.Title != "" {
			title = fm.Title
		}
		content = strings.TrimSpace(body)

		// Strip optional leading "# Title"
		lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
		if len(lines) > 0 && strings.HasPrefix(lines[0], "# ") {
			firstTitle := strings.TrimSpace(strings.TrimPrefix(lines[0], "# "))
			if firstTitle != "" {
				if fm.Title == "" {
					title = firstTitle
				}
				content = strings.Join(lines[1:], "\n")
			}
		}
		doc := MarkdownToTipTap(content)
		p, err := s.pageSvc.CreatePage(CreatePageInput{
			ParentID:    parentID,
			Title:       title,
			Icon:        "📄",
			ContentJSON: doc,
			Summary:     fm.Summary,
			Tags:        fm.Tags,
		})
		if err != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("%s: %v", f.Filename, err))
			continue
		}
		summary.PagesCreated++
		summary.PageIDs = append(summary.PageIDs, p.ID)
	}
	if summary.PagesCreated == 0 && len(summary.Errors) > 0 {
		return summary, errors.New(strings.Join(summary.Errors, "; "))
	}
	return summary, nil
}

var notionHexSuffixRe = regexp.MustCompile(`\s+[0-9a-fA-F]{32}$`)

func cleanNotionName(name string) string {
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	cleaned := notionHexSuffixRe.ReplaceAllString(base, "")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		cleaned = base
	}
	return cleaned
}

// ImportNotionZipReader imports a Notion Markdown/CSV export archive from any io.ReaderAt (such as a streamed temp file).
func (s *IOService) ImportNotionZipReader(r io.ReaderAt, size int64, parentID *string) (*ImportSummary, error) {
	return s.ImportNotionZip(r, size, parentID)
}

// ImportNotionZip imports a Notion Markdown/CSV export archive, reconstructing hierarchy, assets, databases, and links.
func (s *IOService) ImportNotionZip(r io.ReaderAt, size int64, parentID *string) (*ImportSummary, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("无法解析 Zip 文件: %w", err)
	}

	// Unwrap nested Export-xxx.zip to a temp file on disk if Notion wrapped the export inside a single outer zip
	if len(zr.File) == 1 && strings.HasSuffix(strings.ToLower(zr.File[0].Name), ".zip") {
		rc, err := zr.File[0].Open()
		if err != nil {
			return nil, err
		}
		tmpFile, err := os.CreateTemp("", "woqu-notion-inner-*.zip")
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		tmpPath := tmpFile.Name()
		defer func() {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}()
		written, copyErr := io.Copy(tmpFile, io.LimitReader(rc, maxNotionZipTotalBytes+1))
		_ = rc.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		if written > maxNotionZipTotalBytes {
			return nil, errors.New("压缩包体积超过最大允许限制")
		}
		zr, err = zip.NewReader(tmpFile, written)
		if err != nil {
			return nil, err
		}
	}

	summary := &ImportSummary{PageIDs: []string{}}
	assetURLMap := make(map[string]string) // zip path -> /uploads/...

	type mdEntry struct {
		zipPath string
		dir     string
		title   string
		content string
	}
	type csvEntry struct {
		zipPath string
		dir     string
		title   string
		content string
	}

	var mdFiles []mdEntry
	var csvFiles []csvEntry
	var totalExtracted int64

	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		slashPath := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(slashPath, "/") {
			continue
		}
		cleanPath := path.Clean(slashPath)
		if cleanPath == "." || cleanPath == ".." || strings.HasPrefix(cleanPath, "../") || strings.Contains(cleanPath, "/../") || strings.HasPrefix(cleanPath, "/") {
			continue
		}
		if strings.HasPrefix(cleanPath, "__MACOSX/") || cleanPath == "__MACOSX" {
			continue
		}
		baseName := path.Base(cleanPath)
		if strings.HasPrefix(baseName, "._") || baseName == ".DS_Store" {
			continue
		}
		ext := strings.ToLower(path.Ext(cleanPath))

		rc, err := f.Open()
		if err != nil {
			continue
		}
		remaining := maxNotionZipTotalBytes - totalExtracted
		entryLimit := maxNotionZipEntryBytes
		if remaining < entryLimit {
			entryLimit = remaining
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, entryLimit+1))
		_ = rc.Close()
		if readErr != nil {
			continue
		}
		if int64(len(data)) > entryLimit {
			return nil, errors.New("压缩包解压体积超过最大允许限制")
		}
		totalExtracted += int64(len(data))

		switch ext {
		case ".md", ".markdown":
			mdFiles = append(mdFiles, mdEntry{
				zipPath: cleanPath,
				dir:     path.Dir(cleanPath),
				title:   cleanNotionName(baseName),
				content: strings.TrimPrefix(string(data), "\ufeff"),
			})
		case ".csv":
			csvFiles = append(csvFiles, csvEntry{
				zipPath: cleanPath,
				dir:     path.Dir(cleanPath),
				title:   cleanNotionName(baseName),
				content: strings.TrimPrefix(string(data), "\ufeff"),
			})
		case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".pdf":
			asset, err := s.assetSvc.SaveUpload(baseName, "", nil, bytes.NewReader(data))
			if err == nil {
				assetURLMap[cleanPath] = asset.URL
				summary.AssetsImported++
			}
		}
	}

	if len(mdFiles) == 0 && len(csvFiles) == 0 {
		return nil, errors.New("压缩包中未检测到 Markdown 或 CSV 文件")
	}

	// Process shallower Markdown files first so parent pages map their directory before child pages are placed.
	sort.SliceStable(mdFiles, func(i, j int) bool {
		di := strings.Count(mdFiles[i].zipPath, "/")
		dj := strings.Count(mdFiles[j].zipPath, "/")
		if di != dj {
			return di < dj
		}
		return mdFiles[i].zipPath < mdFiles[j].zipPath
	})

	// Build folder hierarchy: map directory path -> created parent page ID
	dirPageMap := map[string]*string{".": parentID}
	ensureDir := func(dir string) *string {
		if dir == "." || dir == "" || dir == "/" {
			return parentID
		}
		if existing, ok := dirPageMap[dir]; ok {
			return existing
		}
		parts := strings.Split(dir, "/")
		curPath := ""
		curParent := parentID
		for _, part := range parts {
			if part == "" || part == "." {
				continue
			}
			if curPath == "" {
				curPath = part
			} else {
				curPath += "/" + part
			}
			if cached, ok := dirPageMap[curPath]; ok {
				curParent = cached
				continue
			}
			folderTitle := cleanNotionName(part)
			p, err := s.pageSvc.CreatePage(CreatePageInput{
				ParentID: curParent,
				Title:    folderTitle,
				Icon:     "📁",
			})
			if err == nil {
				id := p.ID
				dirPageMap[curPath] = &id
				curParent = &id
				summary.PagesCreated++
				summary.PageIDs = append(summary.PageIDs, id)
			}
		}
		return curParent
	}

	// Pass 1: create all Markdown pages
	pathToPage := make(map[string]*models.Page)
	for _, entry := range mdFiles {
		pParent := ensureDir(entry.dir)
		mdBody := rewriteAssetLinks(entry.content, entry.dir, assetURLMap)
		doc := MarkdownToTipTap(mdBody)
		p, err := s.pageSvc.CreatePage(CreatePageInput{
			ParentID:    pParent,
			Title:       entry.title,
			Icon:        "📄",
			ContentJSON: doc,
			Tags:        []string{"Notion导入"},
		})
		if err == nil {
			pathToPage[entry.zipPath] = p
			stemPath := strings.TrimSuffix(entry.zipPath, path.Ext(entry.zipPath))
			if _, exists := dirPageMap[stemPath]; !exists {
				pid := p.ID
				dirPageMap[stemPath] = &pid
			}
			summary.PagesCreated++
			summary.PageIDs = append(summary.PageIDs, p.ID)
		}
	}

	// Pass 2: resolve internal .md links into pageMention nodes
	mdLinkRe := regexp.MustCompile(`\[([^\]]+)\]\(([^)]+\.md)\)`)
	for _, entry := range mdFiles {
		p, ok := pathToPage[entry.zipPath]
		if !ok {
			continue
		}
		if !mdLinkRe.MatchString(entry.content) {
			continue
		}
		updatedBody := rewriteAssetLinks(entry.content, entry.dir, assetURLMap)
		// Replace internal md links with [[PageTitle]] markers or convert links after parsing
		doc := MarkdownToTipTap(updatedBody)
		root, _ := ParseTipTapDoc(doc)
		changed := rewriteTipTapMDLinks(&root, entry.dir, pathToPage)
		if changed {
			raw, _ := json.Marshal(root)
			rawMsg := json.RawMessage(raw)
			_, _ = s.pageSvc.UpdatePage(p.ID, UpdatePageInput{ContentJSON: &rawMsg})
		}
	}

	// Import CSV databases
	for _, entry := range csvFiles {
		cr := csv.NewReader(strings.NewReader(strings.TrimPrefix(entry.content, "\ufeff")))
		records, err := cr.ReadAll()
		if err != nil || len(records) == 0 {
			continue
		}
		headers := records[0]
		if len(headers) == 0 {
			continue
		}
		pParent := ensureDir(entry.dir)
		dbMeta, err := s.dbSvc.CreateDatabase(CreateDatabaseInput{
			ParentPageID: pParent,
			Title:        entry.title,
			Icon:         "🗃️",
		})
		if err != nil {
			continue
		}
		schema := []models.PropertySchema{{ID: "prop_title", Name: headers[0], Type: "title", Width: 220}}
		colIDs := []string{"prop_title"}
		for i := 1; i < len(headers); i++ {
			cid := fmt.Sprintf("prop_col_%d", i)
			colIDs = append(colIDs, cid)
			schema = append(schema, models.PropertySchema{ID: cid, Name: headers[i], Type: "text", Width: 160})
		}
		_, _ = s.dbSvc.UpdateSchema(dbMeta.ID, schema)
		for _, row := range records[1:] {
			if len(row) == 0 {
				continue
			}
			rowTitle := strings.TrimSpace(row[0])
			props := map[string]any{}
			for i := 1; i < len(row) && i < len(colIDs); i++ {
				props[colIDs[i]] = row[i]
			}
			_, _ = s.dbSvc.CreateRow(dbMeta.ID, rowTitle, props)
		}
		summary.DatabasesCreated++
	}

	return summary, nil
}

func rewriteAssetLinks(md, currentDir string, assetMap map[string]string) string {
	imgRe := regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
	return imgRe.ReplaceAllStringFunc(md, func(match string) string {
		parts := imgRe.FindStringSubmatch(match)
		if len(parts) < 3 {
			return match
		}
		alt := parts[1]
		rawTarget := parts[2]
		decoded, err := url.PathUnescape(rawTarget)
		if err != nil {
			decoded = rawTarget
		}
		joined := path.Clean(path.Join(currentDir, decoded))
		if u, ok := assetMap[joined]; ok {
			return fmt.Sprintf("![%s](%s)", alt, u)
		}
		if u, ok := assetMap[decoded]; ok {
			return fmt.Sprintf("![%s](%s)", alt, u)
		}
		return match
	})
}

func rewriteTipTapMDLinks(n *TipTapNode, currentDir string, pathToPage map[string]*models.Page) bool {
	changed := false
	for i := range n.Content {
		child := &n.Content[i]
		if child.Type == "text" && len(child.Marks) > 0 {
			for _, m := range child.Marks {
				if m.Type == "link" {
					href := getStrAttr(m.Attrs, "href")
					if strings.HasSuffix(strings.ToLower(href), ".md") {
						decoded, err := url.PathUnescape(href)
						if err != nil {
							decoded = href
						}
						targetPath := path.Clean(path.Join(currentDir, decoded))
						if targetPage, ok := pathToPage[targetPath]; ok {
							child.Type = "pageMention"
							child.Text = ""
							child.Marks = nil
							child.Attrs = map[string]any{
								"id":    targetPage.ID,
								"label": targetPage.Title,
							}
							changed = true
							break
						}
					}
				}
			}
		}
		if len(child.Content) > 0 {
			if rewriteTipTapMDLinks(child, currentDir, pathToPage) {
				changed = true
			}
		}
	}
	return changed
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	clean := strings.TrimSpace(replacer.Replace(name))
	if clean == "" {
		return "document"
	}
	return clean
}
