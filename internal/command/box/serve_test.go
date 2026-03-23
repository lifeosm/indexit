package box

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"go.octolab.org/toolset/indexit/internal/box"
)

func TestRangePlayback(t *testing.T) {
	d := t.TempDir()
	note, movie := filepath.Join(d, "index.md"), filepath.Join(d, "movie.mp4")
	full, hot := filepath.Join(d, "full.it"), filepath.Join(d, "hot.it")
	raw := strings.Repeat("a", 1<<20) + "123456"
	require.NoError(t, os.WriteFile(movie, []byte(raw), 0600))
	require.NoError(t, os.WriteFile(note, []byte("text"), 0600))
	run(t, "pack", full, note, movie)
	run(t, "copy", full, hot, "--light")
	a, err := box.Open(hot)
	require.NoError(t, err)
	defer a.Close()
	_, err = a.Source("movie.mp4", "")
	require.ErrorContains(t, err, "omitted")
	source, err := a.Source("movie.mp4", full)
	require.NoError(t, err)
	defer source.Close()
	f, err := source.Lookup("movie.mp4")
	require.NoError(t, err)
	handler := mediaHandler(source, f, "video/mp4", "localhost", "/token")
	for _, tc := range []struct {
		method, url, requestRange string
		code                      int
		body                      string
	}{
		{"GET", "localhost/token", "bytes=1048574-1048577", 206, "aa12"},
		{"GET", "localhost/token", "bytes=-4", 206, "3456"},
		{"GET", "localhost/token", "bytes=1048582-", 416, ""},
		{"HEAD", "localhost/token", "", 200, ""},
		{"GET", "localhost/wrong", "", 404, ""},
		{"GET", "other/token", "", 404, ""},
		{"POST", "localhost/token", "", 405, ""},
	} {
		r := httptest.NewRequestWithContext(t.Context(), tc.method, "http://"+tc.url, nil)
		if tc.requestRange != "" {
			r.Header.Set("Range", tc.requestRange)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		require.Equal(t, tc.code, w.Code)
		if tc.code < 400 {
			require.Equal(t, "bytes", w.Header().Get("Accept-Ranges"))
			require.Equal(t, "video/mp4", w.Header().Get("Content-Type"))
			require.Equal(t, tc.body, w.Body.String())
		}
	}
	require.Equal(t, "aa12", run(t, "cat", full, "movie.mp4", "--offset", "1048574", "--length", "4"))
	require.Empty(t, run(t, "restore", hot, "movie.mp4", full))
	require.Empty(t, run(t, "omit", hot, "movie.mp4", full))
	require.Empty(t, run(t, "compact", hot))
}

func TestEditCommands(t *testing.T) {
	d := t.TempDir()
	note := filepath.Join(d, "index.md")
	full, hot := filepath.Join(d, "full.it"), filepath.Join(d, "hot.it")
	require.NoError(t, os.WriteFile(note, []byte("text"), 0600))
	run(t, "pack", full, note)
	run(t, "copy", full, hot, "--light")
	cmd := New()
	cmd.SetIn(bytes.NewBufferString("edited"))
	cmd.SetArgs([]string{"put", hot, "-", "--name", "index.md", "--replace"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, run(t, "sync", full, hot), `"target":"full"`)
	require.Equal(t, "text", run(t, "cat", full))
	run(t, "sync", full, hot, "--apply")
	require.Equal(t, "edited", run(t, "cat", full))
	run(t, "put", hot, note, "--name", "foo.md")
	run(t, "extract", hot, "foo.md", filepath.Join(d, "foo.md"))
	run(t, "rm", hot, "foo.md")
	require.NotContains(t, run(t, "list", hot), "foo.md")
}
