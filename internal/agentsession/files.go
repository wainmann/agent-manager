package agentsession

import (
	"bufio"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/YoanWai/agent-manager/internal/sqliteuri"
	_ "modernc.org/sqlite"
)

// ResolvePath canonicalizes a directory so a session launched via a
// symlinked path (macOS /tmp -> /private/tmp) still matches the store
// entry, which records the resolved path. Unresolvable paths compare raw.
func ResolvePath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return p
}

// FirstLine reads the line a record file opens with. A read failure fails
// the scan: a skipped file could hide the conversation a snapshot has to
// record.
func FirstLine(path string) (line []byte, err error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	if scanner.Scan() {
		return scanner.Bytes(), nil
	}
	return nil, ScanErr(scanner)
}

// ScanErr is why a scan stopped. An oversized line is a record the scan
// cannot parse, not a file it cannot read, so it is skipped like any other
// malformed record.
func ScanErr(scanner *bufio.Scanner) error {
	if errors.Is(scanner.Err(), bufio.ErrTooLong) {
		return nil
	}
	return scanner.Err()
}

// OpenReadOnly opens a tool's SQLite store read-only, so the manager's
// reads never contend with the tool's own writers.
func OpenReadOnly(path string) (*sql.DB, error) {
	if path == "" {
		return nil, fmt.Errorf("no database path")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteuri.ReadOnly(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}
