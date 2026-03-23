package box

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type writer struct {
	store
	tx *sql.Tx
}

func (w writer) save(ctx context.Context, m Manifest) error {
	if err := m.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(data) > maxManifest {
		return errors.New("catalog too large")
	}
	sum := sha256.Sum256(data)
	_, err = w.tx.ExecContext(ctx, "INSERT OR REPLACE INTO "+w.schema+".catalog VALUES (1,?,?)", sum[:], data)
	return err
}

func (w writer) drop(ctx context.Context, rev string) error {
	_, err := w.tx.ExecContext(ctx, "DELETE FROM "+w.schema+".chunks WHERE rev=?", rev)
	return err
}

// Bound memory even for non-seekable input. Check both size and hash on transfers.
func (w writer) ingest(ctx context.Context, f *File, r io.Reader) error {
	h := sha256.New()
	buf := make([]byte, chunkSize)
	var size int64
	for part := 0; ; part++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.ReadFull(r, buf)
		if err == io.EOF {
			break
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return err
		}
		data := buf[:n]
		h.Write(data)
		sum := sha256.Sum256(data)
		if _, e := w.tx.ExecContext(ctx, "INSERT INTO "+w.schema+".chunks VALUES (?,?,?,?)", f.Revision, part, sum[:], data); e != nil {
			return e
		}
		size += int64(n)
		if err == io.ErrUnexpectedEOF {
			break
		}
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if f.SHA256 != "" && (f.Size != size || f.SHA256 != digest) {
		return fmt.Errorf("%s: transfer verification failed", f.Name)
	}
	f.Size, f.SHA256 = size, digest
	return nil
}

func (w writer) importFile(ctx context.Context, f *File, path string) error {
	src, info, err := openRegular(path)
	if err != nil {
		return err
	}
	defer src.Close()
	if err = w.ingest(ctx, f, io.LimitReader(src, info.Size())); err != nil {
		return err
	}
	after, err := src.Stat()
	if err != nil {
		return err
	}
	if f.Size != info.Size() || f.Size != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("input changed: %q", path)
	}
	return nil
}

func publish(ctx context.Context, dst string, build func(string) error) error {
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("%q: %w", dst, os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".indexit-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = build(tmp.Name()); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Link(tmp.Name(), dst)
}

func create(ctx context.Context, dst string, m Manifest, fill func(writer, *File) error) error {
	if err := checkPath(dst); err != nil {
		return err
	}
	return publish(ctx, dst, func(tmp string) error {
		loc, err := uri(tmp, true)
		if err != nil {
			return err
		}
		db, err := connect(loc)
		if err != nil {
			return err
		}
		defer db.Close()
		for _, q := range []string{"PRAGMA auto_vacuum=INCREMENTAL", "PRAGMA journal_mode=DELETE", fmt.Sprintf("PRAGMA application_id=%d", applicationID), fmt.Sprintf("PRAGMA user_version=%d", version), catalogSQL, chunksSQL, indexSQL} {
			if _, err = db.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		w := writer{store{tx, "main"}, tx}
		for i := range m.Files {
			f := &m.Files[i]
			if f.Present {
				if err = fill(w, f); err != nil {
					return err
				}
			}
		}
		if err = w.save(ctx, m); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return db.Close()
	})
}

func Pack(ctx context.Context, dst, entry string, paths []string) error {
	m := Manifest{Version: version, UID: id(), CopyID: id(), Entry: entry}
	inputs := map[string]string{}
	seen := map[string]bool{}
	for _, path := range paths {
		name := filepath.Base(path)
		if !validName(name) || seen[key(name)] || len(inputs) >= maxFiles {
			return fmt.Errorf("invalid or duplicate name %q", name)
		}
		seen[key(name)] = true
		inputs[name] = path
		m.Files = append(m.Files, File{Name: name, Revision: id(), Present: true})
	}
	if _, ok := inputs[entry]; !ok {
		return errors.New("entry must be present")
	}
	slices.SortFunc(m.Files, func(a, b File) int { return strings.Compare(a.Name, b.Name) })
	return create(ctx, dst, m, func(w writer, f *File) error { return w.importFile(ctx, f, inputs[f.Name]) })
}

// Keep the projection policy and playback types stable across operating systems.
var mediaTypes = map[string]string{
	".aac": "audio/aac", ".aif": "audio/aiff", ".aiff": "audio/aiff", ".caf": "audio/x-caf",
	".flac": "audio/flac", ".m4a": "audio/mp4", ".mp3": "audio/mpeg", ".oga": "audio/ogg",
	".ogg": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav", ".wma": "audio/x-ms-wma",
	".avi": "video/x-msvideo", ".m2ts": "video/mp2t", ".m4v": "video/mp4", ".mkv": "video/x-matroska",
	".mov": "video/quicktime", ".mp4": "video/mp4", ".mpeg": "video/mpeg", ".mpg": "video/mpeg",
	".ogv": "video/ogg", ".webm": "video/webm", ".wmv": "video/x-ms-wmv",
}

func (f File) MediaType() string {
	return mediaTypes[strings.ToLower(filepath.Ext(f.Name))]
}

func (a *Archive) Copy(ctx context.Context, dst string, light bool, omit []string) error {
	if a.Parent != "" {
		return errors.New("create projections from a full container")
	}
	m := a.Manifest
	m.Files, m.Removed = slices.Clone(m.Files), slices.Clone(m.Removed)
	m.CopyID, m.Parent, m.Light = id(), a.CopyID, light
	for _, name := range omit {
		if _, err := a.Lookup(name); err != nil {
			return err
		}
		if name == m.Entry {
			return errors.New("cannot omit the entry")
		}
	}
	for i, f := range m.Files {
		m.Files[i].Base = f.Revision
		m.Files[i].Present = f.Name == m.Entry || (!light || f.MediaType() == "") && !slices.Contains(omit, f.Name)
	}
	for i, f := range m.Removed {
		m.Removed[i].Base = f.Revision
	}
	source := store{a.db, "main"}
	return create(ctx, dst, m, func(w writer, f *File) error { return w.ingest(ctx, f, source.section(ctx, *f)) })
}
