package core

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/milux-ltd/research-participants/internal/lang"
	"github.com/milux-ltd/research-participants/internal/update"
)

//go:embed migrations/*.sql
var migrations embed.FS

// UserErr is a problem the person can fix; its text is safe to show them.
type UserErr string

func (e UserErr) Error() string { return string(e) }

var (
	// ErrNotFound also covers records the caller may not know exist.
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("you do not have permission to do that")
)

type App struct {
	DB     *sql.DB
	Keys   *Keys
	Zone   *time.Location
	Mailer Mailer // nil when no mail server is configured
	SSO    *SSO   // nil when single sign-on is not configured
	Langs  *lang.Set
	URL    string // public address, without a trailing slash
	// Networked is true when other computers can reach this server.
	Networked bool
	Updater   *update.Updater // nil outside the Mac app
	// Dir holds the database, and KeyFile what unlocks it.
	Dir, KeyFile string
}

func absolute(path string) string {
	if full, err := filepath.Abs(path); err == nil {
		return full
	}
	return path
}

// Open opens the database in dir, creating it and its key on first use.
func Open(dir, keyFile string) (*App, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "participants.db")
	if keyFile == "" {
		keyFile = filepath.Join(dir, "participants.key")
	}
	_, err := os.Stat(path)
	fresh := errors.Is(err, os.ErrNotExist)
	master, err := LoadOrCreateKey(keyFile, fresh)
	if err != nil {
		return nil, err
	}
	keys, err := NewKeys(master)
	if err != nil {
		return nil, err
	}
	if fresh {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, err
		}
		f.Close()
	}
	dsn := "file:" + path + "?_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(on)&_pragma=secure_delete(on)&_pragma=synchronous(FULL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	a := &App{DB: db, Keys: keys, Dir: absolute(dir), KeyFile: absolute(keyFile), Zone: time.UTC, Langs: lang.Load(filepath.Join(dir, "languages"))}
	if err := a.migrate(keys); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

func (a *App) migrate(keys *Keys) error {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	var version int
	if err := a.DB.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(entries) {
		return fmt.Errorf("this database was made by a newer version of the kit (schema %d, this program knows %d)", version, len(entries))
	}
	for i := version; i < len(entries); i++ {
		body, err := migrations.ReadFile("migrations/" + entries[i].Name())
		if err != nil {
			return err
		}
		tx, err := a.DB.Begin()
		if err != nil {
			return err
		}
		if _, err = tx.Exec(string(body)); err == nil {
			_, err = tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1))
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", entries[i].Name(), err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	// A key check catches the wrong key at start, before anything is written with it.
	var sealed []byte
	err = a.DB.QueryRow("SELECT value FROM settings WHERE key='key_check'").Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = a.DB.Exec("INSERT INTO settings(key,value) VALUES('key_check',?)", keys.Seal("key_check", "ok"))
		return err
	}
	if err != nil {
		return err
	}
	if _, err := keys.Open("key_check", sealed); err != nil {
		return errors.New("the key file does not belong to this database")
	}
	return nil
}

// Backup writes a consistent copy of the database. The key is not included.
func (a *App) Backup(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	if _, err := a.DB.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// all runs a query and fills a slice of T, matching columns to `db` tags.
func all[T any](ctx context.Context, q querier, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []T
	typ := reflect.TypeFor[T]()
	index := make([][]int, len(cols))
	for i, c := range cols {
		for _, f := range reflect.VisibleFields(typ) {
			if f.Tag.Get("db") == c {
				index[i] = f.Index
			}
		}
		if index[i] == nil {
			return nil, fmt.Errorf("%s has no field for column %q", typ, c)
		}
	}
	for rows.Next() {
		var item T
		v := reflect.ValueOf(&item).Elem()
		dest := make([]any, len(cols))
		for i := range cols {
			dest[i] = v.FieldByIndex(index[i]).Addr().Interface()
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// one returns the first row, or ErrNotFound.
func one[T any](ctx context.Context, q querier, query string, args ...any) (T, error) {
	items, err := all[T](ctx, q, query, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	if len(items) == 0 {
		var zero T
		return zero, ErrNotFound
	}
	return items[0], nil
}

type num struct {
	N int64 `db:"n"`
}

func count(ctx context.Context, q querier, query string, args ...any) (int64, error) {
	v, err := one[num](ctx, q, query, args...)
	return v.N, err
}

// tx runs fn in one write transaction. Every change and its audit entry share one.
func (a *App) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// erasing is tx for deletions that must reach the disk: it also empties the
// write-ahead log, which would otherwise hold the old pages for a while.
func (a *App) erasing(ctx context.Context, fn func(*sql.Tx) error) error {
	if err := a.tx(ctx, fn); err != nil {
		return err
	}
	_, err := a.DB.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

func insert(ctx context.Context, tx *sql.Tx, query string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const stamp = "2006-01-02T15:04:05Z"

func now() string                          { return time.Now().UTC().Format(stamp) }
func monthsFrom(t time.Time, m int) string { return t.UTC().AddDate(0, m, 0).Format(stamp) }

func clean(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}
