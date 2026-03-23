package box

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func file(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	return path
}

func open(t *testing.T, path string) *Archive {
	t.Helper()
	a, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, a.Close()) })
	return a
}

func pair(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	full, hot := filepath.Join(dir, "full.it"), filepath.Join(dir, "hot.it")
	require.NoError(t, Pack(t.Context(), full, "index.md", []string{
		file(t, dir, "index.md", "first"), file(t, dir, "transcript.txt", "speech"), file(t, dir, "empty", ""),
		file(t, dir, "cover.jpg", "photo"), file(t, dir, "movie.MP4", strings.Repeat("a", chunkSize)+"after"),
	}))
	require.NoError(t, open(t, full).Copy(t.Context(), hot, true, nil))
	return full, hot
}

func read(t *testing.T, path, name string) string {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, open(t, path).Write(t.Context(), name, &b))
	return b.String()
}

func input(name, data string) Input {
	return Input{Name: name, Path: "-", Replace: true, Stdin: strings.NewReader(data)}
}

func TestStorage(t *testing.T) {
	ctx := t.Context()
	full, hot := pair(t)
	a, b := open(t, full), open(t, hot)
	require.Equal(t, a.UID, b.UID)
	require.NotEqual(t, a.CopyID, b.CopyID)
	require.Equal(t, a.CopyID, b.Parent)
	require.NoError(t, a.Verify(ctx))
	require.NoError(t, b.Verify(ctx))
	require.Equal(t, "photo", read(t, hot, "cover.jpg"))
	require.Empty(t, read(t, hot, "empty"))
	require.Len(t, Diff(a.Manifest, b.Manifest).Changes, 1)
	require.ErrorContains(t, b.Write(ctx, "movie.MP4", io.Discard), "omitted")
	require.Error(t, a.Copy(ctx, hot, true, nil))
	require.Error(t, b.Copy(ctx, hot+"x.it", true, nil))
	require.Error(t, a.Copy(ctx, hot+"x.it", true, []string{"index.md"}))
	require.Error(t, a.Copy(ctx, hot+"x.it", true, []string{"other"}))
	require.Error(t, Remove(ctx, full, "index.md"))
	require.Error(t, Presence(ctx, hot, "index.md", full, false))
	r, err := a.Reader(ctx, "movie.MP4")
	require.NoError(t, err)
	data := make([]byte, 7)
	n, err := r.ReadAt(data, chunkSize-2)
	require.NoError(t, err)
	require.Equal(t, 7, n)
	require.Equal(t, "aaafter", string(data))
	require.NoError(t, Presence(ctx, hot, "movie.MP4", full, true))
	require.Equal(t, read(t, full, "movie.MP4"), read(t, hot, "movie.MP4"))
	require.NoError(t, Presence(ctx, hot, "movie.MP4", full, false))
	before, err := os.Stat(hot)
	require.NoError(t, err)
	require.NoError(t, Compact(ctx, hot))
	after, err := os.Stat(hot)
	require.NoError(t, err)
	require.Less(t, after.Size(), before.Size())
	require.NoError(t, open(t, hot).Verify(ctx))
	output := filepath.Join(t.TempDir(), "cover")
	require.NoError(t, a.Extract(ctx, "cover.jpg", output))
	require.ErrorIs(t, a.Extract(ctx, "index.md", output), os.ErrExist)
	result, err := os.ReadFile(output)
	require.NoError(t, err)
	require.Equal(t, "photo", string(result))
}

func TestSafeInputs(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	box := filepath.Join(dir, "file ? # %.it")
	note := file(t, dir, "index.md", "text")
	link := filepath.Join(dir, "alias")
	require.NoError(t, os.Symlink(note, link))
	for _, paths := range [][]string{{note, note}, {note, dir}, {note, link}, {note, file(t, t.TempDir(), "INDEX.md", "")}, {note, file(t, dir, "a\\b", "")}} {
		require.Error(t, Pack(ctx, box, "index.md", paths))
		_, err := os.Lstat(box)
		require.ErrorIs(t, err, os.ErrNotExist)
	}
	require.Equal(t, key("e\u0301.md"), key("É.MD"))
	require.Error(t, Pack(ctx, filepath.Join(dir, ".it"), "index.md", []string{note}))
	require.Error(t, Pack(ctx, box, "absent", []string{note}))
	require.NoError(t, Pack(ctx, box, "index.md", []string{note}))
	require.Equal(t, "text", read(t, box, "index.md"))
	require.ErrorIs(t, Pack(ctx, box, "index.md", []string{note}), os.ErrExist)
	require.NoError(t, os.Symlink(box, link+".it"))
	_, err := Open(link + ".it")
	require.Error(t, err)
	require.NoError(t, os.Link(box, link+"2.it"))
	require.Error(t, Put(ctx, link+"2.it", input("index.md", "bad")))
	for _, name := range []string{"", "..", "é/1", "a\tb", "bad\x1b", " x", strings.Repeat("x", 256)} {
		require.False(t, validName(name))
	}
	_, err = Open(file(t, dir, "plain.it", strings.Repeat("x", 300)))
	require.Error(t, err)
}

func TestProjectionSync(t *testing.T) {
	ctx := t.Context()
	full, hot := pair(t)
	rev := open(t, hot).member("index.md").Revision
	update := input("index.md", "notes")
	update.Expected = rev
	update.Replace = false
	require.NoError(t, Put(ctx, hot, update))
	require.ErrorContains(t, Put(ctx, hot, update), "stale")
	require.Error(t, Put(ctx, hot, Input{Name: "index.md", Path: "-", Stdin: strings.NewReader("override")}))
	require.NoError(t, Put(ctx, hot, input("ideas.md", "new")))
	require.Error(t, Presence(ctx, hot, "ideas.md", full, false))
	require.NoError(t, Presence(ctx, hot, "cover.jpg", full, false))
	require.NoError(t, Put(ctx, full, input("movie.MP4", "replacement")))
	require.NoError(t, Put(ctx, full, input("next.wav", "audio")))
	require.NoError(t, Put(ctx, full, input("transcript.txt", "regenerated")))
	actions, err := Plan(full, hot)
	require.NoError(t, err)
	require.Len(t, actions, 5)
	require.Equal(t, "first", read(t, full, "index.md"))
	_, err = open(t, hot).Source("movie.MP4", full)
	require.Error(t, err)
	applied, err := Sync(ctx, full, hot, false)
	require.NoError(t, err)
	require.Equal(t, actions, applied)
	again, err := Sync(ctx, full, hot, false)
	require.NoError(t, err)
	require.Empty(t, again)
	require.Equal(t, "photo", read(t, full, "cover.jpg"))
	require.False(t, open(t, hot).member("cover.jpg").Present)
	require.False(t, open(t, hot).member("next.wav").Present)
	require.False(t, open(t, hot).member("movie.MP4").Present)
	require.Equal(t, "notes", read(t, full, "index.md"))
	require.Equal(t, "new", read(t, full, "ideas.md"))
	require.Equal(t, "regenerated", read(t, hot, "transcript.txt"))
	require.NoError(t, open(t, hot).Verify(ctx))
	require.NoError(t, open(t, full).Verify(ctx))
	unrelated, _ := pair(t)
	_, err = Sync(ctx, unrelated, hot, false)
	require.Error(t, err)
	_, err = open(t, hot).Source("movie.MP4", unrelated)
	require.Error(t, err)
}

func TestDivergenceAndDeletes(t *testing.T) {
	ctx := t.Context()
	full, hot := pair(t)
	require.NoError(t, Put(ctx, hot, input("transcript.txt", "manual")))
	require.NoError(t, Put(ctx, full, input("transcript.txt", "generated")))
	require.NoError(t, Put(ctx, hot, input("index.md", "offline")))
	_, err := Sync(ctx, full, hot, true)
	require.ErrorContains(t, err, "conflict")
	require.Equal(t, "first", read(t, full, "index.md"))
	require.Equal(t, "manual", read(t, hot, "transcript.txt"))
	require.Equal(t, "generated", read(t, full, "transcript.txt"))
	require.NoError(t, Remove(ctx, hot, "transcript.txt"))
	_, err = Sync(ctx, full, hot, true)
	require.ErrorContains(t, err, "conflict")
	require.NoError(t, Put(ctx, hot, input("transcript.txt", "generated")))
	_, err = Sync(ctx, full, hot, false)
	require.NoError(t, err)
	require.NoError(t, Remove(ctx, hot, "movie.MP4"))
	require.NoError(t, Remove(ctx, full, "empty"))
	_, err = Sync(ctx, full, hot, false)
	require.ErrorContains(t, err, "allow-deletes")
	require.True(t, open(t, full).member("movie.MP4").Present)
	_, err = Sync(ctx, full, hot, true)
	require.NoError(t, err)
	for _, path := range []string{full, hot} {
		require.True(t, open(t, path).member("movie.MP4").Deleted)
		require.True(t, open(t, path).member("empty").Deleted)
		require.NoError(t, open(t, path).Verify(ctx))
	}
	actions, err := Sync(ctx, full, hot, false)
	require.NoError(t, err)
	require.Empty(t, actions)
}

func damage(t *testing.T, path, query string, args ...any) {
	t.Helper()
	loc, err := location(path, true)
	require.NoError(t, err)
	db, err := sql.Open("sqlite3", loc)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.ExecContext(t.Context(), query, args...)
	require.NoError(t, err)
}

func TestCorruption(t *testing.T) {
	ctx := t.Context()
	full, hot := pair(t)
	require.NoError(t, Put(ctx, hot, input("ideas.md", "changed")))
	require.NoError(t, Put(ctx, full, input("index.md", "changed")))
	require.NoError(t, Put(ctx, hot, input("transcript.txt", "damaged")))
	rev := open(t, hot).member("transcript.txt").Revision
	damage(t, hot, "UPDATE chunks SET data=zeroblob(length(data)) WHERE rev=?", rev)
	require.Error(t, open(t, hot).Verify(ctx))
	_, err := Sync(ctx, full, hot, false)
	require.ErrorContains(t, err, "damaged chunk")
	require.Empty(t, open(t, full).member("ideas.md").Name)
	require.Equal(t, "first", read(t, hot, "index.md"))
	require.Equal(t, "speech", read(t, full, "transcript.txt"))
	dst := filepath.Join(t.TempDir(), "result")
	require.Error(t, open(t, hot).Extract(ctx, "transcript.txt", dst))
	_, err = os.Stat(dst)
	require.ErrorIs(t, err, os.ErrNotExist)
	damage(t, full, "DELETE FROM chunks WHERE part=1")
	require.Error(t, open(t, full).Verify(ctx))
	require.NoError(t, open(t, full).Copy(ctx, hot+"2.it", true, nil))
	damage(t, full, "CREATE TRIGGER bad AFTER DELETE ON chunks BEGIN DELETE FROM catalog; END")
	_, err = Open(full)
	require.Error(t, err)
	damage(t, hot, "PRAGMA user_version=3")
	_, err = Open(hot)
	require.Error(t, err)
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("source interrupted") }

func TestRollback(t *testing.T) {
	full, _ := pair(t)
	in := input("index.md", "")
	in.Stdin = io.MultiReader(strings.NewReader(strings.Repeat("a", chunkSize)), brokenReader{})
	require.Error(t, Put(t.Context(), full, in))
	require.Equal(t, "first", read(t, full, "index.md"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.Error(t, Put(ctx, full, input("index.md", "changed")))
	require.NoError(t, open(t, full).Verify(t.Context()))
}

func TestCatalogIntegrity(t *testing.T) {
	full, _ := pair(t)
	damage(t, full, "UPDATE catalog SET hash=zeroblob(32)")
	_, err := Open(full)
	require.ErrorContains(t, err, "catalog SHA-256 mismatch")
}

func TestPortableNamesBeforeTransfer(t *testing.T) {
	ctx := t.Context()
	for _, names := range [][2]string{{"Notes.md", "notes.md"}, {"é.md", "e\u0301.md"}} {
		full, hot := pair(t)
		require.NoError(t, Put(ctx, full, input(names[0], "left")))
		require.NoError(t, Put(ctx, hot, input(names[1], "right")))
		acts, err := Plan(full, hot)
		require.NoError(t, err)
		require.Equal(t, []Action{{names[1], "conflict", false}}, acts)
		_, err = Sync(ctx, full, hot, true)
		require.ErrorContains(t, err, "conflict")
		require.Equal(t, "left", read(t, full, names[0]))
		require.Equal(t, "right", read(t, hot, names[1]))
	}
	full, _ := pair(t)
	in := input("INDEX.md", "")
	in.Stdin = brokenReader{}
	require.ErrorContains(t, Put(ctx, full, in), "ambiguous")
	dst := filepath.Join(t.TempDir(), "out.it")
	require.ErrorContains(t, Pack(ctx, dst, "missing", []string{"large.mp4"}), "entry")
	require.ErrorContains(t, Pack(ctx, dst, "A", []string{"A", "a"}), "duplicate")
}

func TestRemovalBeforeFirstSync(t *testing.T) {
	ctx := t.Context()
	full, hot := pair(t)
	for _, p := range []string{full, hot} {
		require.NoError(t, Put(ctx, p, input("tmp.txt", "short-lived")))
		require.NoError(t, Remove(ctx, p, "tmp.txt"))
		actions, err := Sync(ctx, full, hot, false)
		require.NoError(t, err)
		require.Empty(t, actions)
		for _, change := range Diff(open(t, full).Manifest, open(t, hot).Manifest).Changes {
			require.NotEqual(t, "tmp.txt", change.Name)
		}
	}
	for _, p := range []string{hot, full} {
		require.NoError(t, Remove(ctx, p, "cover.jpg"))
	}
	_, err := Sync(ctx, full, hot, false)
	require.NoError(t, err)
	require.NoError(t, Put(ctx, hot, input("Cover.jpg", "replacement")))
	_, err = Sync(ctx, full, hot, false)
	require.NoError(t, err)
	require.Equal(t, "replacement", read(t, full, "Cover.jpg"))
	require.Equal(t, "replacement", read(t, hot, "Cover.jpg"))
	require.Empty(t, open(t, full).member("cover.jpg").Name)
	actions, err := Plan(full, hot)
	require.NoError(t, err)
	require.Empty(t, actions)
}

func TestMediaSelection(t *testing.T) {
	for name, want := range map[string]string{"movie.MP4": "video/mp4", "voice.m4a": "audio/mp4", "clip.mov": "video/quicktime", "picture.jpg": "", "note.md": "", "script.ts": ""} {
		require.Equal(t, want, File{Name: name}.MediaType())
	}
}

// Simulate an interrupted write in a disposable child. Rollback via defer
// would leave no hot journal to recover on the next read.
func TestInterruptedSave(t *testing.T) {
	if path := os.Getenv("INDEXIT_TEST_CRASH_BOX"); path != "" {
		err := edit(t.Context(), path, func(w writer, m *Manifest) error {
			if err := w.drop(t.Context(), m.member("index.md").Revision); err != nil {
				return err
			}
			if _, err := w.tx.ExecContext(t.Context(), "PRAGMA cache_size=4"); err != nil {
				return err
			}
			f := File{Revision: id()}
			if err := w.ingest(t.Context(), &f, bytes.NewReader(make([]byte, 2*chunkSize))); err != nil {
				return err
			}
			os.Exit(77)
			return nil
		})
		t.Fatalf("expected interrupted write, got %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "crash.it")
	require.NoError(t, Pack(t.Context(), path, "index.md", []string{file(t, dir, "index.md", "initial")}))
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInterruptedSave$")
	cmd.Env = append(os.Environ(), "INDEXIT_TEST_CRASH_BOX="+path)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit, "%s", out)
	require.Equal(t, 77, exit.ExitCode(), "%s", out)
	require.FileExists(t, path+"-journal")
	require.Equal(t, "initial", read(t, path, "index.md"))
	require.NoError(t, open(t, path).Verify(t.Context()))
	require.NoFileExists(t, path+"-journal")
}
