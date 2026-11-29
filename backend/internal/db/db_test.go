package db

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestSQLiteCJKFTS5AndBackupRestore(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "woqu.db")
	uploadsDir := filepath.Join(tmpDir, "uploads")
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploadsDir, "hello.txt"), []byte("attachment-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	// Verify PRAGMA user_version migration baseline and idempotency
	ver, err := SchemaVersion(store.DB())
	if err != nil || ver != LatestSchemaVersion {
		t.Fatalf("expected user_version=%d, got %d err=%v", LatestSchemaVersion, ver, err)
	}
	if err := RunMigrations(store.DB()); err != nil {
		t.Fatalf("idempotent RunMigrations failed: %v", err)
	}
	if err := store.Ping(context.Background()); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	if err := store.Checkpoint(); err != nil {
		t.Fatalf("Checkpoint failed: %v", err)
	}

	now := "2026-11-23T12:00:00Z"
	_, err = store.DB().Exec(`
		INSERT INTO pages (id, title, plain_text, summary, created_at, updated_at)
		VALUES ('p1', '产品设计文档', '这是一个支持多维看板和自动摘要的系统，支持Go与React。', '核心摘要内容', ?, ?)`,
		now, now)
	if err != nil {
		t.Fatalf("insert page failed: %v", err)
	}

	_, err = store.DB().Exec(`
		INSERT INTO pages_fts (page_id, title_seg, content_seg, summary_seg, tags_seg)
		VALUES ('p1', ?, ?, ?, '')`,
		SegmentCJK("产品设计文档"),
		SegmentCJK("这是一个支持多维看板和自动摘要的系统，支持Go与React。"),
		SegmentCJK("核心摘要内容"))
	if err != nil {
		t.Fatalf("insert fts failed: %v", err)
	}

	for _, kw := range []string{"看板", "摘要", "设计", "React", "Go"} {
		q := BuildFTSQuery(kw)
		var id string
		err := store.DB().QueryRow(`SELECT page_id FROM pages_fts WHERE pages_fts MATCH ?`, q).Scan(&id)
		if err != nil || id != "p1" {
			t.Fatalf("FTS5 search for %q (query=%q) failed: id=%q err=%v", kw, q, id, err)
		}
	}

	// Verify special punctuation doesn't break FTS5 MATCH
	if q := BuildFTSQuery(`C++ / (看板): "test"-1`); q == "" {
		t.Fatal("expected non-empty sanitized FTS query")
	} else {
		rows, err := store.DB().Query(`SELECT page_id FROM pages_fts WHERE pages_fts MATCH ?`, q)
		if err != nil {
			t.Fatalf("sanitized query caused FTS5 syntax error: %v", err)
		}
		_ = rows.Close()
	}

	// Backup to zip file on disk
	zipPath := filepath.Join(tmpDir, "backup.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := CreateBackupZip(store, tmpDir, zf); err != nil {
		_ = zf.Close()
		t.Fatalf("CreateBackupZip failed: %v", err)
	}
	_ = zf.Close()

	// Mutate DB and remove attachment
	_, _ = store.DB().Exec(`DELETE FROM pages WHERE id = 'p1'`)
	_ = os.Remove(filepath.Join(uploadsDir, "hello.txt"))

	// Restore streaming directly from disk file via RestoreBackupZipFile
	if err := RestoreBackupZipFile(store, tmpDir, zipPath); err != nil {
		t.Fatalf("RestoreBackupZipFile failed: %v", err)
	}

	var restoredTitle string
	if err := store.DB().QueryRow(`SELECT title FROM pages WHERE id = 'p1'`).Scan(&restoredTitle); err != nil {
		t.Fatalf("expected restored page p1: %v", err)
	}
	if restoredTitle != "产品设计文档" {
		t.Fatalf("unexpected restored title: %q", restoredTitle)
	}
	data, err := os.ReadFile(filepath.Join(uploadsDir, "hello.txt"))
	if err != nil || string(data) != "attachment-data" {
		t.Fatalf("expected restored upload file, got %q err=%v", string(data), err)
	}
}

func TestRestoreBackupZipSecurityAndRollback(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "woqu.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := "2026-11-23T12:00:00Z"
	_, err = store.DB().Exec(`INSERT INTO pages (id, title, created_at, updated_at) VALUES ('keep-1', '保留页', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Zip Slip paths (backslash / leading slash / ..) must be rejected
	for _, badPath := range []string{`uploads\..\..\evil.txt`, `/uploads/evil.txt`, `../woqu.db`} {
		var zbuf bytes.Buffer
		zw := zip.NewWriter(&zbuf)
		w, _ := zw.Create(badPath)
		_, _ = w.Write([]byte("pwn"))
		_ = zw.Close()

		if err := RestoreBackupZip(store, tmpDir, bytes.NewReader(zbuf.Bytes()), int64(zbuf.Len())); err == nil {
			t.Fatalf("expected zip slip rejection for %q", badPath)
		}
	}

	// 2. Corrupt woqu.db in zip must fail validation and leave live DB intact
	var corruptBuf bytes.Buffer
	zw := zip.NewWriter(&corruptBuf)
	w, _ := zw.Create("woqu.db")
	_, _ = w.Write([]byte("not a sqlite database"))
	_ = zw.Close()
	if err := RestoreBackupZip(store, tmpDir, bytes.NewReader(corruptBuf.Bytes()), int64(corruptBuf.Len())); err == nil {
		t.Fatal("expected invalid sqlite backup to fail")
	}
	var title string
	if err := store.DB().QueryRow(`SELECT title FROM pages WHERE id = 'keep-1'`).Scan(&title); err != nil || title != "保留页" {
		t.Fatalf("expected live DB preserved after failed restore, got title=%q err=%v", title, err)
	}

	// 3. Future schema version must be rejected safely
	if _, err := store.DB().Exec(`PRAGMA user_version = 999;`); err != nil {
		t.Fatal(err)
	}
	if err := RunMigrations(store.DB()); err == nil {
		t.Fatal("expected RunMigrations to reject future schema version 999")
	}
	_, _ = store.DB().Exec(`PRAGMA user_version = 1;`)
}

func TestReadPoolConcurrentReadsAndBackupRestoreSwap(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "woqu.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	// 1. Read pool is distinct from writer DB and enforces PRAGMA query_only = ON
	if store.ReadDB() == store.DB() {
		t.Fatal("expected file-backed Store.ReadDB() to be separate from Store.DB()")
	}
	var queryOnly int
	if err := store.ReadDB().QueryRow(`PRAGMA query_only;`).Scan(&queryOnly); err != nil || queryOnly != 1 {
		t.Fatalf("expected query_only=1 on ReadDB, got %d err=%v", queryOnly, err)
	}
	now := "2026-11-29T10:00:00.000000000Z"
	if _, err := store.ReadDB().Exec(`INSERT INTO pages (id, title, created_at, updated_at) VALUES ('ro-fail', 'readonly', ?, ?)`, now, now); err == nil {
		t.Fatal("expected INSERT on ReadDB() to fail due to PRAGMA query_only = ON")
	}

	// 2. Concurrent readers on AcquireReadPool/ReadDB alongside writer mutations under WAL
	if _, err := store.DB().Exec(`INSERT INTO pages (id, title, created_at, updated_at) VALUES ('seed-1', '初始页', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 32)
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				conn, release, err := store.AcquireReadPool()
				if err != nil {
					errCh <- err
					return
				}
				var cnt int
				qErr := conn.QueryRow(`SELECT count(*) FROM pages`).Scan(&cnt)
				release()
				if qErr != nil || cnt < 1 {
					errCh <- fmt.Errorf("worker %d iter %d: cnt=%d err=%v", worker, i, cnt, qErr)
					return
				}
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			id := fmt.Sprintf("conc-%d", i)
			if _, err := store.DB().Exec(`INSERT INTO pages (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`, id, "并发写入", now, now); err != nil {
				errCh <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent WAL read/write error: %v", err)
	}

	// 3. Backup -> mutate -> RestoreBackupZipFile properly closes & swaps ReadDB as well
	zipPath := filepath.Join(tmpDir, "pool-backup.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := CreateBackupZip(store, tmpDir, zf); err != nil {
		_ = zf.Close()
		t.Fatalf("CreateBackupZip failed: %v", err)
	}
	_ = zf.Close()

	if _, err := store.DB().Exec(`DELETE FROM pages WHERE id = 'seed-1'`); err != nil {
		t.Fatal(err)
	}
	var beforeCount int
	if err := store.ReadDB().QueryRow(`SELECT count(*) FROM pages WHERE id = 'seed-1'`).Scan(&beforeCount); err != nil || beforeCount != 0 {
		t.Fatalf("expected seed-1 deleted before restore, got count=%d err=%v", beforeCount, err)
	}

	if err := RestoreBackupZipFile(store, tmpDir, zipPath); err != nil {
		t.Fatalf("RestoreBackupZipFile failed with active read pool: %v", err)
	}

	var restoredTitle string
	if err := store.ReadDB().QueryRow(`SELECT title FROM pages WHERE id = 'seed-1'`).Scan(&restoredTitle); err != nil || restoredTitle != "初始页" {
		t.Fatalf("expected ReadDB() to observe restored page after swap, got title=%q err=%v", restoredTitle, err)
	}
	if _, err := store.ReadDB().Exec(`DELETE FROM pages WHERE id = 'seed-1'`); err == nil {
		t.Fatal("expected ReadDB() to remain query_only after RestoreBackupZipFile swap")
	}

	// 4. In-memory DB safely falls back to writer DB
	memStore, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	defer memStore.Close()
	if memStore.ReadDB() != memStore.DB() {
		t.Fatal("expected :memory: Store.ReadDB() to fall back to Store.DB()")
	}
}
