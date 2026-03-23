package box

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
)

// One reader per request. Cache only the current part, including during seeks.
type reader struct {
	ctx   context.Context
	store store
	file  File
	part  int64
	data  []byte
}

func (r *reader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative offset")
	}
	n := 0
	for n < len(p) {
		if err := r.ctx.Err(); err != nil {
			return n, err
		}
		if off >= r.file.Size {
			return n, io.EOF
		}
		part := off / chunkSize
		if r.data == nil || r.part != part {
			var data, digest []byte
			want := min(chunkSize, r.file.Size-part*chunkSize)
			err := r.store.q.QueryRowContext(r.ctx, "SELECT data,hash FROM "+r.store.schema+".chunks WHERE rev=? AND part=? AND length(data)=? AND length(hash)=32", r.file.Revision, part, want).Scan(&data, &digest)
			if err != nil {
				return n, fmt.Errorf("%s: missing or invalid chunk %d: %w", r.file.Name, part, err)
			}
			sum := sha256.Sum256(data)
			if !bytes.Equal(sum[:], digest) {
				return n, fmt.Errorf("%s: damaged chunk %d", r.file.Name, part)
			}
			r.part, r.data = part, data
		}
		k := copy(p[n:], r.data[off%chunkSize:])
		n += k
		off += int64(k)
	}
	return n, nil
}

func (s store) section(ctx context.Context, f File) *io.SectionReader {
	return io.NewSectionReader(&reader{ctx: ctx, store: s, file: f}, 0, f.Size)
}

func (a *Archive) Reader(ctx context.Context, name string) (*io.SectionReader, error) {
	f, err := a.Lookup(name)
	if err != nil {
		return nil, err
	}
	return (store{a.db, "main"}).section(ctx, f), nil
}

func (a *Archive) Write(ctx context.Context, name string, w io.Writer) error {
	f, err := a.Lookup(name)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), (store{a.db, "main"}).section(ctx, f))
	if err != nil {
		return err
	}
	if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return fmt.Errorf("%q: SHA-256 mismatch", name)
	}
	return nil
}

func (a *Archive) Verify(ctx context.Context) error {
	var expected, actual int64
	for _, f := range a.Files {
		if f.Present {
			if err := a.Write(ctx, f.Name, io.Discard); err != nil {
				return err
			}
			expected += (f.Size + chunkSize - 1) / chunkSize
		}
	}
	if err := a.db.QueryRowContext(ctx, "SELECT count(*) FROM chunks").Scan(&actual); err != nil {
		return err
	}
	if actual != expected {
		return errors.New("unexpected chunks outside catalog")
	}
	return nil
}

func (a *Archive) Preview(name string, limit int64) ([]byte, error) {
	ctx := context.Background()
	r, err := a.Reader(ctx, name)
	if err != nil {
		return nil, err
	}
	if r.Size() > limit {
		return io.ReadAll(io.LimitReader(r, limit))
	}
	var b bytes.Buffer
	err = a.Write(ctx, name, &b)
	return b.Bytes(), err
}

func (a *Archive) Extract(ctx context.Context, name, dst string) error {
	return publish(ctx, dst, func(tmp string) error {
		f, err := os.OpenFile(tmp, os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		err = a.Write(ctx, name, f)
		if err == nil {
			err = f.Sync()
		}
		if e := f.Close(); err == nil {
			err = e
		}
		return err
	})
}

// Source pins an omitted member to the exact revision recorded by this projection.
func (a *Archive) Source(name, from string) (*Archive, error) {
	f, err := a.Lookup(name)
	if err == nil {
		return a, nil
	}
	if from == "" || f.Name == "" || f.Deleted {
		return nil, err
	}
	b, err := Open(from)
	if err != nil {
		return nil, err
	}
	other, err := b.Lookup(name)
	if err != nil || b.Parent != "" || a.Parent != b.CopyID || a.UID != b.UID || f.Revision != other.Revision || f.SHA256 != other.SHA256 || f.Size != other.Size {
		_ = b.Close()
		return nil, errors.New("source does not hold the matching root and file revision")
	}
	return b, nil
}
