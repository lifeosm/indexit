package box

import (
	"context"
	"errors"
	"fmt"
	"io"
)

func edit(ctx context.Context, path string, apply func(writer, *Manifest) error) error {
	loc, err := location(path, true)
	if err != nil {
		return err
	}
	db, err := connect(loc)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	w := writer{store{tx, "main"}, tx}
	m, err := w.load(ctx)
	if err != nil {
		return err
	}
	if err = apply(w, &m); err != nil {
		return err
	}
	if err = w.save(ctx, m); err != nil {
		return err
	}
	return tx.Commit()
}

type Input struct {
	Name, Path, Expected string
	Replace              bool
	Stdin                io.Reader
}

func Put(ctx context.Context, path string, in Input) error {
	if !validName(in.Name) {
		return errors.New("invalid member name")
	}
	return edit(ctx, path, func(w writer, m *Manifest) error {
		old := m.byKey()[key(in.Name)]
		if old.Name == "" && len(m.Files)+len(m.Removed) >= maxFiles {
			return errors.New("container member limit exceeded")
		}
		if old.Name != "" && old.Name != in.Name {
			if !old.Deleted {
				return fmt.Errorf("ambiguous member: use %q", old.Name)
			}
			m.forget(old.Name)
		}
		if in.Expected != "" && old.Revision != in.Expected {
			return errors.New("stale revision: reload before saving")
		}
		if old.Name != "" && !old.Deleted && !in.Replace && in.Expected == "" {
			return errors.New("member already exists: use --replace or --if-revision")
		}
		if old.Present {
			if err := w.drop(ctx, old.Revision); err != nil {
				return err
			}
		}
		f := File{Name: in.Name, Revision: id(), Base: old.Base, Present: true}
		if in.Path == "-" {
			if in.Stdin == nil {
				return errors.New("missing standard input")
			}
			if err := w.ingest(ctx, &f, in.Stdin); err != nil {
				return err
			}
		} else if err := w.importFile(ctx, &f, in.Path); err != nil {
			return err
		}
		m.set(f)
		return nil
	})
}

func Remove(ctx context.Context, path, name string) error {
	return edit(ctx, path, func(w writer, m *Manifest) error {
		if name == m.Entry {
			return errors.New("cannot remove the entry")
		}
		old := m.member(name)
		if old.Name == "" || old.Deleted {
			return fmt.Errorf("unknown member %q", name)
		}
		if err := w.drop(ctx, old.Revision); err != nil {
			return err
		}
		if m.Parent != "" && old.Base == "" {
			// A local addition never existed in the full catalog.
			m.forget(name)
		} else {
			m.set(File{Name: name, Revision: id(), Base: old.Base, Deleted: true})
		}
		return nil
	})
}

// A projection may discard bytes only after checking that its full copy has them.
func Presence(ctx context.Context, path, name, full string, restore bool) error {
	a, err := Open(full)
	if err != nil {
		return err
	}
	defer a.Close()
	src, err := a.Lookup(name)
	if err != nil {
		return err
	}
	return edit(ctx, path, func(w writer, m *Manifest) error {
		f := m.member(name)
		if m.Parent != a.CopyID || a.Parent != "" || m.UID != a.UID || f.Revision != src.Revision || f.SHA256 != src.SHA256 || f.Size != src.Size || f.Base != f.Revision {
			return errors.New("full copy does not match this projection and revision")
		}
		if name == m.Entry || f.Present == restore {
			return errors.New("entry or unchanged local presence")
		}
		if restore {
			if err := w.ingest(ctx, &f, (store{a.db, "main"}).section(ctx, src)); err != nil {
				return err
			}
		} else {
			if err := a.Write(ctx, name, io.Discard); err != nil {
				return err
			}
			if err := w.drop(ctx, f.Revision); err != nil {
				return err
			}
		}
		f.Present = restore
		m.set(f)
		return nil
	})
}

func Compact(ctx context.Context, path string) error {
	loc, err := location(path, true)
	if err != nil {
		return err
	}
	db, err := connect(loc)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err = (store{db, "main"}).load(ctx); err != nil {
		return err
	}
	for {
		var free int
		if err = db.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&free); err != nil || free == 0 {
			return err
		}
		if _, err = db.ExecContext(ctx, "PRAGMA incremental_vacuum(4096)"); err != nil {
			return err
		}
	}
}
