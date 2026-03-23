package box

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

type Action struct {
	Name   string `json:"name"`
	Target string `json:"target"`
	Delete bool   `json:"delete,omitempty"`
}

func plan(full, hot Manifest) ([]Action, error) {
	if full.Parent != "" || hot.Parent != full.CopyID || hot.UID != full.UID || hot.Entry != full.Entry {
		return nil, errors.New("expected a full container and its direct projection")
	}
	actions := []Action{}
	left, right := full.byKey(), hot.byKey()
	fullCount, hotCount := len(left), len(right)
	for _, pair := range pairs(left, right) {
		c, h := pair[0], pair[1]
		switch {
		case c.Name == "" && h.Base != "":
			return nil, fmt.Errorf("missing full inventory record for %q", h.Name)
		case c.Deleted && h.Name == "" || h.Deleted && c.Name == "":
			// No member on the receiving side and no shared deletion to propagate.
			continue
		case c.Revision == h.Revision:
			if c.Name != h.Name || c.Size != h.Size || c.SHA256 != h.SHA256 || c.Deleted != h.Deleted || h.Base != h.Revision {
				return nil, fmt.Errorf("inconsistent revision for %q", c.Name)
			}
		case c.Revision == h.Base:
			actions = append(actions, Action{h.Name, "full", h.Deleted && !c.Deleted})
			if c.Name == "" {
				fullCount++
			}
		case h.Revision == h.Base:
			actions = append(actions, Action{c.Name, "projection", c.Deleted && !h.Deleted})
			if h.Name == "" {
				hotCount++
			}
		case c.Name == h.Name && c.Deleted == h.Deleted && c.Size == h.Size && c.SHA256 == h.SHA256:
			// Independent identical edits or two removals only need a shared revision.
			actions = append(actions, Action{c.Name, "projection", false})
		default:
			actions = append(actions, Action{h.Name, "conflict", false})
		}
	}
	if fullCount > maxFiles || hotCount > maxFiles {
		return nil, errors.New("sync exceeds container member limit")
	}
	return actions, nil
}

func pairs(a, b map[string]File) [][2]File {
	keys := make([]string, 0, len(a)+len(b))
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	result := make([][2]File, 0, len(keys))
	for _, k := range keys {
		result = append(result, [2]File{a[k], b[k]})
	}
	return result
}

func Plan(path, other string) ([]Action, error) {
	a, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	b, err := Open(other)
	if err != nil {
		return nil, err
	}
	defer b.Close()
	return plan(a.Manifest, b.Manifest)
}

// Recompute under both write locks. In DELETE journal mode an attached database
// participates in the same SQLite commit and rollback as the main database.
func Sync(ctx context.Context, path, other string, deletes bool) ([]Action, error) {
	loc, err := location(path, true)
	if err != nil {
		return nil, err
	}
	peer, err := location(other, true)
	if err != nil {
		return nil, err
	}
	if loc == peer {
		return nil, errors.New("need two distinct paths")
	}
	db, err := connect(loc)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "ATTACH DATABASE ? AS hot", peer); err != nil {
		return nil, err
	}
	if _, err = conn.ExecContext(ctx, "PRAGMA hot.synchronous=FULL"); err != nil {
		return nil, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	full, hot := writer{store{tx, "main"}, tx}, writer{store{tx, "hot"}, tx}
	a, err := full.load(ctx)
	if err != nil {
		return nil, err
	}
	b, err := hot.load(ctx)
	if err != nil {
		return nil, err
	}
	acts, err := plan(a, b)
	if err != nil || len(acts) == 0 {
		return acts, err
	}
	for _, act := range acts {
		if act.Target == "conflict" {
			return nil, fmt.Errorf("conflict for %q: resolve both versions first", act.Name)
		}
		if act.Delete && !deletes {
			return nil, fmt.Errorf("deletion of %q requires --allow-deletes", act.Name)
		}
	}
	left, right := a.byKey(), b.byKey()
	for _, act := range acts {
		k := key(act.Name)
		c, h := left[k], right[k]
		if act.Target == "full" {
			if !h.Present && !h.Deleted {
				return nil, fmt.Errorf("missing source for %q", h.Name)
			}
			next := h
			next.Base = ""
			if err = full.receive(ctx, c, next, hot.store); err != nil {
				return nil, err
			}
			if c.Name != next.Name {
				a.forget(c.Name)
			}
			a.set(next)
			h.Base = h.Revision
			b.set(h)
		} else {
			next := c
			next.Base = c.Revision
			known := h.Name != "" && !h.Deleted
			if (known && !h.Present) || (!known && b.Light && c.MediaType() != "") {
				next.Present = false
			}
			if err = hot.receive(ctx, h, next, full.store); err != nil {
				return nil, err
			}
			if h.Name != next.Name {
				b.forget(h.Name)
			}
			b.set(next)
		}
	}
	if err = full.save(ctx, a); err != nil {
		return nil, err
	}
	if err = hot.save(ctx, b); err != nil {
		return nil, err
	}
	return acts, tx.Commit()
}

func (w writer) receive(ctx context.Context, old, next File, src store) error {
	if old.Present {
		if err := w.drop(ctx, old.Revision); err != nil {
			return err
		}
	}
	if next.Present {
		return w.ingest(ctx, &next, src.section(ctx, next))
	}
	return nil
}
