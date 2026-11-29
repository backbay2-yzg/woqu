package db

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxBackupEntryBytes int64 = 512 * 1024 * 1024
	maxBackupTotalBytes int64 = 512 * 1024 * 1024
)

// CreateBackupZip creates a hot consistent backup of the SQLite database via VACUUM INTO
// together with the uploads directory, streaming the result as a zip archive.
func CreateBackupZip(store *Store, dataDir string, w io.Writer) error {
	if store == nil {
		return errors.New("database store is nil")
	}
	conn, release, err := store.AcquireRead()
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp("", "woqu-backup-*.db")
	if err != nil {
		release()
		return err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	_ = os.Remove(tmpPath)
	defer os.Remove(tmpPath)

	escaped := strings.ReplaceAll(tmpPath, `'`, `''`)
	_, vacuumErr := conn.Exec(fmt.Sprintf("VACUUM INTO '%s';", escaped))
	release()
	if vacuumErr != nil {
		return fmt.Errorf("vacuum into backup failed: %w", vacuumErr)
	}

	zw := zip.NewWriter(w)
	defer zw.Close()

	dbReader, err := os.Open(tmpPath)
	if err != nil {
		return err
	}
	dbEntry, err := zw.Create("woqu.db")
	if err != nil {
		_ = dbReader.Close()
		return err
	}
	if _, err := io.Copy(dbEntry, dbReader); err != nil {
		_ = dbReader.Close()
		return err
	}
	_ = dbReader.Close()

	uploadsDir := filepath.Join(dataDir, "uploads")
	if info, err := os.Stat(uploadsDir); err == nil && info.IsDir() {
		err = filepath.WalkDir(uploadsDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			// Double-check via Lstat to avoid following symlinks
			if linfo, lerr := os.Lstat(p); lerr != nil || linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(uploadsDir, p)
			if err != nil {
				return err
			}
			zipPath := filepath.ToSlash(filepath.Join("uploads", rel))
			entry, err := zw.Create(zipPath)
			if err != nil {
				return err
			}
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(entry, f)
			return err
		})
		if err != nil {
			return err
		}
	}

	return zw.Close()
}

func hasWindowsDrivePrefix(p string) bool {
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	c := p[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func safeBackupZipPath(rawName string) (string, error) {
	if strings.ContainsRune(rawName, '\x00') {
		return "", errors.New("unsafe zip entry path detected")
	}
	slash := strings.ReplaceAll(rawName, "\\", "/")
	if strings.HasPrefix(slash, "/") || hasWindowsDrivePrefix(slash) {
		return "", errors.New("unsafe zip entry path detected")
	}
	cleaned := path.Clean(slash)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") || hasWindowsDrivePrefix(cleaned) {
		return "", errors.New("unsafe zip entry path detected")
	}
	local := filepath.FromSlash(cleaned)
	if !filepath.IsLocal(local) {
		return "", errors.New("unsafe zip entry path detected")
	}
	return cleaned, nil
}

// RestoreBackupZipFile streams a backup zip directly from disk without buffering the archive in RAM.
func RestoreBackupZipFile(store *Store, dataDir string, zipPath string) error {
	f, err := os.Open(zipPath)
	if err != nil {
		return fmt.Errorf("failed to open backup archive: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat backup archive: %w", err)
	}
	return RestoreBackupZip(store, dataDir, f, info.Size())
}

// RestoreBackupZip validates and restores a full backup zip into dataDir, hot-swapping the active Store.
func RestoreBackupZip(store *Store, dataDir string, r io.ReaderAt, size int64) error {
	if store == nil {
		return errors.New("database store is nil")
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return fmt.Errorf("invalid zip archive: %w", err)
	}

	stagingDir, err := os.MkdirTemp("", "woqu-restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stagingDir)

	var foundDB bool
	var totalWritten int64
	stagingUploads := filepath.Join(stagingDir, "uploads")
	if err := os.MkdirAll(stagingUploads, 0o755); err != nil {
		return err
	}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		cleanName, err := safeBackupZipPath(f.Name)
		if err != nil {
			return err
		}

		var destPath string
		if cleanName == "woqu.db" {
			destPath = filepath.Join(stagingDir, "woqu.db")
			foundDB = true
		} else if strings.HasPrefix(cleanName, "uploads/") {
			rel := strings.TrimPrefix(cleanName, "uploads/")
			relFS := filepath.FromSlash(rel)
			if relFS == "" || !filepath.IsLocal(relFS) {
				return errors.New("unsafe zip entry path detected")
			}
			destPath = filepath.Join(stagingUploads, relFS)
			relCheck, relErr := filepath.Rel(stagingUploads, destPath)
			if relErr != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
				return errors.New("unsafe zip entry path detected")
			}
		} else {
			continue
		}

		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(destPath)
		if err != nil {
			_ = rc.Close()
			return err
		}
		remaining := maxBackupTotalBytes - totalWritten
		entryLimit := maxBackupEntryBytes
		if remaining < entryLimit {
			entryLimit = remaining
		}
		written, copyErr := io.Copy(out, io.LimitReader(rc, entryLimit+1))
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if written > entryLimit {
			return errors.New("backup archive exceeds maximum allowed extracted size")
		}
		totalWritten += written
	}

	if !foundDB {
		return errors.New("backup archive does not contain woqu.db")
	}

	stagedDBPath := filepath.Join(stagingDir, "woqu.db")
	if err := validateSQLiteFile(stagedDBPath); err != nil {
		return err
	}

	return store.WithWriteLock(func(currentDB **sql.DB) error {
		store.closeAllLocked()

		dbPath := store.DBPath()
		targetUploads := filepath.Join(dataDir, "uploads")
		rollbackDB := dbPath + ".pre-restore"
		rollbackUploads := targetUploads + ".pre-restore"
		_ = os.Remove(rollbackDB)
		_ = os.RemoveAll(rollbackUploads)

		_ = os.Remove(dbPath + "-wal")
		_ = os.Remove(dbPath + "-shm")

		hasOldDB := false
		if _, err := os.Stat(dbPath); err == nil {
			if err := os.Rename(dbPath, rollbackDB); err != nil {
				_ = store.Reopen()
				return err
			}
			hasOldDB = true
		}
		hasOldUploads := false
		if _, err := os.Stat(targetUploads); err == nil {
			if err := os.Rename(targetUploads, rollbackUploads); err != nil {
				if hasOldDB {
					_ = os.Rename(rollbackDB, dbPath)
				}
				_ = store.Reopen()
				return err
			}
			hasOldUploads = true
		}

		rollback := func(cause error) error {
			store.closeAllLocked()
			_ = os.Remove(dbPath + "-wal")
			_ = os.Remove(dbPath + "-shm")
			_ = os.Remove(dbPath)
			_ = os.RemoveAll(targetUploads)
			if hasOldDB {
				_ = os.Rename(rollbackDB, dbPath)
			}
			if hasOldUploads {
				_ = os.Rename(rollbackUploads, targetUploads)
			}
			_ = store.Reopen()
			return cause
		}

		if err := copyFile(stagedDBPath, dbPath); err != nil {
			return rollback(err)
		}
		if err := copyDir(stagingUploads, targetUploads); err != nil {
			return rollback(err)
		}
		if err := store.Reopen(); err != nil {
			return rollback(err)
		}

		if hasOldDB {
			_ = os.Remove(rollbackDB)
		}
		if hasOldUploads {
			_ = os.RemoveAll(rollbackUploads)
		}
		return nil
	})
}

func validateSQLiteFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	header := make([]byte, 16)
	_, err = io.ReadFull(f, header)
	_ = f.Close()
	if err != nil || !bytes.Equal(header, []byte("SQLite format 3\x00")) {
		return errors.New("invalid SQLite database file in backup")
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("failed to open restored db: %w", err)
	}
	defer conn.Close()
	var check string
	if err := conn.QueryRow("PRAGMA quick_check;").Scan(&check); err != nil || strings.ToLower(check) != "ok" {
		return fmt.Errorf("restored db failed integrity check: %v %s", err, check)
	}
	ver, err := SchemaVersion(conn)
	if err != nil {
		return fmt.Errorf("failed to inspect restored db schema version: %w", err)
	}
	if ver > LatestSchemaVersion {
		return fmt.Errorf("backup database schema version %d is newer than supported version %d", ver, LatestSchemaVersion)
	}
	var count int
	if err := conn.QueryRow("SELECT count(*) FROM pages").Scan(&count); err != nil {
		return fmt.Errorf("restored db missing core schema: %w", err)
	}
	return nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}
