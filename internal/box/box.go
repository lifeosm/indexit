// Package box stores editable notes and their attachments in a single SQLite file.
package box

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"golang.org/x/sys/unix"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	version       = 1
	applicationID = 0x49544258 // ITBX
	maxFiles      = 1024
	maxManifest   = 2 << 20
	chunkSize     = 1 << 20
	catalogSQL    = "CREATE TABLE catalog (id INTEGER PRIMARY KEY CHECK(id=1), hash BLOB NOT NULL, data BLOB NOT NULL) STRICT"
	chunksSQL     = "CREATE TABLE chunks (rev TEXT NOT NULL, part INTEGER NOT NULL, hash BLOB NOT NULL, data BLOB NOT NULL) STRICT"
	indexSQL      = "CREATE UNIQUE INDEX by_part ON chunks(rev,part)"
)

type File struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Revision string `json:"revision"`
	Present  bool   `json:"present"`
	// Base is the last revision shared with the full copy. Empty denotes a local addition.
	Base    string `json:"base,omitempty"`
	Deleted bool   `json:"deleted,omitempty"`
}

type Manifest struct {
	Version int    `json:"version"`
	UID     string `json:"uid"`
	CopyID  string `json:"copy_id"`
	Parent  string `json:"parent,omitempty"`
	Light   bool   `json:"light,omitempty"`
	Entry   string `json:"entry"`
	Files   []File `json:"files"`
	Removed []File `json:"removed,omitempty"`
}

type Archive struct {
	Manifest
	db *sql.DB
}

func (a *Archive) Close() error { return a.db.Close() }

func id() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Text identifies preview candidates by name, without opening the payload.
func (f File) Text() bool {
	switch strings.ToLower(filepath.Ext(f.Name)) {
	case "", ".md", ".txt", ".vtt", ".srt", ".json", ".jsonl", ".tsv", ".csv", ".yaml", ".yml", ".xml":
		return true
	}
	return false
}

func key(name string) string { return norm.NFD.String(cases.Fold().String(norm.NFD.String(name))) }

func validName(s string) bool {
	if s == "" || len(s) > 255 || !utf8.ValidString(s) || strings.TrimSpace(s) != s ||
		strings.HasSuffix(s, ".") || strings.ContainsAny(s, "/\\:") {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
	}) < 0
}

func validHex(s string, n int) bool {
	if len(s) != n*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil && strings.ToLower(s) == s
}

func checkPath(path string) error {
	if filepath.Ext(path) != ".it" || filepath.Base(path) == ".it" {
		return fmt.Errorf("indexit container %q must have a name and the .it extension", path)
	}
	return nil
}

// openRegular checks the actual descriptor. A swapped symlink must never be
// followed, and a named pipe must not hang an unattended copy.
func openRegular(path string) (*os.File, os.FileInfo, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("expected regular file %q", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		_ = f.Close()
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("input replaced: %q", path)
	}
	return f, info, nil
}

func (m Manifest) validate() error {
	if m.Version != version || !validHex(m.UID, 16) || !validHex(m.CopyID, 16) ||
		(m.Parent != "" && (!validHex(m.Parent, 16) || m.CopyID == m.Parent)) ||
		(m.Light && m.Parent == "") || len(m.Files)+len(m.Removed) > maxFiles {
		return errors.New("invalid .it catalog or unsupported version")
	}
	names, revs := map[string]bool{}, map[string]bool{}
	entry := false
	for _, group := range []struct {
		list    []File
		deleted bool
	}{{m.Files, false}, {m.Removed, true}} {
		for _, f := range group.list {
			k := key(f.Name)
			if !validName(f.Name) || names[k] || revs[f.Revision] || !validHex(f.Revision, 16) ||
				(f.Base != "" && (m.Parent == "" || !validHex(f.Base, 16))) ||
				f.Deleted != group.deleted || f.Size < 0 || f.Size > 1<<48 ||
				(f.Deleted && (f.Present || f.Size != 0 || f.SHA256 != "")) ||
				(!f.Deleted && (!validHex(f.SHA256, sha256.Size) || (!f.Present && (m.Parent == "" || f.Base != f.Revision)))) {
				return fmt.Errorf("invalid or ambiguous member %q", f.Name)
			}
			names[k], revs[f.Revision] = true, true
			entry = entry || (f.Name == m.Entry && f.Present)
		}
	}
	if !entry {
		return errors.New("entry must be present")
	}
	return nil
}

func (m Manifest) member(name string) File {
	for _, group := range [][]File{m.Files, m.Removed} {
		for _, f := range group {
			if f.Name == name {
				return f
			}
		}
	}
	return File{}
}

// Use the portable identity when matching two inventories. CLI reads still
// require the exact spelling so a typo cannot select a different member.
func (m Manifest) byKey() map[string]File {
	result := make(map[string]File, len(m.Files)+len(m.Removed))
	for _, list := range [][]File{m.Files, m.Removed} {
		for _, f := range list {
			result[key(f.Name)] = f
		}
	}
	return result
}

func (m Manifest) Lookup(name string) (File, error) {
	f := m.member(name)
	switch {
	case f.Name == "", f.Deleted:
		return f, fmt.Errorf("unknown member %q", name)
	case !f.Present:
		return f, fmt.Errorf("%q omitted from this copy", name)
	}
	return f, nil
}

func (m *Manifest) forget(name string) {
	match := func(x File) bool { return x.Name == name }
	m.Files = slices.DeleteFunc(m.Files, match)
	m.Removed = slices.DeleteFunc(m.Removed, match)
}

func (m *Manifest) set(f File) {
	m.forget(f.Name)
	list := &m.Files
	if f.Deleted {
		list = &m.Removed
	}
	*list = append(*list, f)
	slices.SortFunc(*list, func(a, b File) int { return strings.Compare(a.Name, b.Name) })
}

// Open existing paths without creation. Always encode the path as a URI so a
// filename cannot set connection parameters. Only a new temporary file is empty.
func location(path string, write bool) (string, error) {
	if err := checkPath(path); err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() < 100 {
		return "", fmt.Errorf("expected a regular .it container: %q", path)
	}
	if write && info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return "", errors.New("refusing to edit a hard-linked container")
	}
	return uri(path, write)
}

func uri(path string, write bool) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	mode := "ro"
	if write {
		mode = "rw"
	}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: "mode=" + mode}
	return u.String(), nil
}

func connect(loc string) (*sql.DB, error) {
	db, err := driver.Open(loc+"&_pragma=busy_timeout(3000)&_pragma=trusted_schema(OFF)&_pragma=cache_size(-4096)&_pragma=mmap_size(0)&_pragma=synchronous(FULL)", func(conn *sqlite3.Conn) error {
		// Also cap the raw row before decoding an untrusted catalog or part.
		conn.Limit(sqlite3.LIMIT_LENGTH, maxManifest+4096)
		conn.Limit(sqlite3.LIMIT_ATTACHED, 1)
		_, err := conn.Config(sqlite3.DBCONFIG_DEFENSIVE, true)
		return err
	})
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// A store addresses main or the one attached projection. Schema names are constants.
type store struct {
	q      queryer
	schema string
}

func (s store) load(ctx context.Context) (Manifest, error) {
	var app, ver, auto int
	var journal string
	for _, v := range []struct {
		name string
		dst  any
	}{{"application_id", &app}, {"user_version", &ver}, {"auto_vacuum", &auto}, {"journal_mode", &journal}} {
		if err := s.q.QueryRowContext(ctx, "PRAGMA "+s.schema+"."+v.name).Scan(v.dst); err != nil {
			return Manifest{}, err
		}
	}
	var ok bool
	if app != applicationID || ver != version || auto != 2 || journal != "delete" {
		return Manifest{}, errors.New("unsupported .it header or journal mode")
	}
	err := s.q.QueryRowContext(ctx, "SELECT count(*)=3 AND sum(sql IN (?,?,?))=3 FROM "+s.schema+".sqlite_schema", catalogSQL, chunksSQL, indexSQL).Scan(&ok)
	if err != nil {
		return Manifest{}, err
	}
	if !ok {
		return Manifest{}, errors.New("unexpected .it schema")
	}
	var data, digest []byte
	if err = s.q.QueryRowContext(ctx, "SELECT data,hash FROM "+s.schema+".catalog WHERE id=1 AND length(data)<=? AND length(hash)=32", maxManifest).Scan(&data, &digest); err != nil {
		return Manifest{}, fmt.Errorf("read catalog: %w", err)
	}
	sum := sha256.Sum256(data)
	if !bytes.Equal(sum[:], digest) {
		return Manifest{}, errors.New("catalog SHA-256 mismatch")
	}
	var m Manifest
	if err = json.Unmarshal(data, &m, json.RejectUnknownMembers(true)); err != nil {
		return Manifest{}, err
	}
	return m, m.validate()
}

// Open normally uses a read-only connection. A hot rollback journal after
// interruption requires SQLite to recover on a writable connection first.
func Open(path string) (*Archive, error) {
	a, err := openDB(path, false)
	if err == nil {
		return a, nil
	}
	if st, e := os.Lstat(path + "-journal"); e != nil || !st.Mode().IsRegular() || st.Size() == 0 || !errors.Is(err, sqlite3.READONLY) {
		return nil, err
	}
	recovery, e := openDB(path, true)
	if e != nil {
		return nil, fmt.Errorf("recover interrupted write on writable storage: %w", e)
	}
	if e = recovery.Close(); e != nil {
		return nil, e
	}
	return openDB(path, false)
}

func openDB(path string, write bool) (*Archive, error) {
	loc, err := location(path, write)
	if err != nil {
		return nil, err
	}
	db, err := connect(loc)
	if err != nil {
		return nil, err
	}
	m, err := (store{db, "main"}).load(context.Background())
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Archive{m, db}, nil
}
