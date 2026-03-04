package syncstore

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestLocalTransfer(t *testing.T) {
	store := Store(filepath.Join(t.TempDir(), "local", "health.db"))
	address := netip.MustParseAddr("127.0.0.1")
	cfg, pin, err := store.TLS(address)
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := store.TLS(address)
	if err != nil || other != pin {
		t.Fatalf("identity changed: %v", err)
	}
	leaf, err := x509.ParseCertificate(cfg.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	actual := sha256.Sum256(leaf.Raw)
	if hex.EncodeToString(actual[:]) != pin {
		t.Fatal("invitation does not identify TLS leaf")
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	invitation := Secret()
	launch := func(invite string, expiry time.Time) (*httptest.Server, *http.Client) {
		s := httptest.NewUnstartedServer(Handler(store, invite, expiry))
		s.TLS = cfg.Clone()
		s.StartTLS()
		t.Cleanup(s.Close)
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots}}}
		t.Cleanup(client.CloseIdleConnections)
		return s, client
	}
	first, client := launch(invitation, time.Now().Add(time.Minute))
	post := func(s *httptest.Server, path, token string, body []byte, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s: got %d, want %d, %v: %s", path, res.StatusCode, want, err, got)
		}
		return got
	}
	// An ordinary unpaired TLS client does not trust the Mac's self-signed leaf.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, first.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := http.DefaultClient.Do(req); err == nil {
		res.Body.Close()
		t.Fatal("unpinned connection succeeded")
	}
	post(first, "/v0/pair", Secret(), nil, 401)
	var pairing Pairing
	if err := json.Unmarshal(post(first, "/v0/pair", invitation, nil, 201), &pairing); err != nil {
		t.Fatal(err)
	}
	post(first, "/v0/pair", invitation, nil, 401)

	raw, err := os.ReadFile("testdata/exchange.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ Batches []Batch }
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	payload := func(b Batch) []byte {
		b.Stream = pairing.Stream
		v, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	batch1, batch2 := payload(fixture.Batches[0]), payload(fixture.Batches[1])
	post(first, "/v0/batches", Secret(), batch1, 401)
	post(first, "/v0/batches", pairing.Token, batch2, 409)
	post(first, "/v0/batches", pairing.Token, bytes.Repeat([]byte("x"), MaxBytes+1), 413)
	post(first, "/v0/batches", pairing.Token, bytes.Replace(batch1, []byte(`"kg"`), []byte(`"lb"`), 1), 400)
	ack := post(first, "/v0/batches", pairing.Token, batch1, 200)
	first.Close()

	second, client2 := launch("", time.Time{})
	client = client2
	if replay := post(second, "/v0/batches", pairing.Token, batch1, 200); !bytes.Equal(replay, ack) {
		t.Fatal("receipt changed")
	}
	post(second, "/v0/batches", pairing.Token, bytes.Replace(batch1, []byte("71.8"), []byte("70.0"), 1), 409)
	post(second, "/v0/batches", pairing.Token, batch2, 200)
	post(second, "/v0/batches", pairing.Token, batch1, 200)
	post(second, "/v0/batches", pairing.Token, batch2, 200)

	// Extending an import preserves its stream and sends older samples at the next sequence.
	older := fixture.Batches[1].Changes[1]
	older.ID = "00000000-0000-4000-8000-000000000010"
	older.Start = "2021-04-01T10:00:00+03:00"
	older.End = older.Start
	extension := fixture.Batches[1]
	extension.Seq = 3
	extension.ID = "00000000-0000-4000-8000-000000000103"
	extension.Changes = []Change{older}
	earlier := payload(extension)
	post(second, "/v0/batches", pairing.Token, earlier, 200)
	post(second, "/v0/batches", pairing.Token, earlier, 200)

	count := 0
	foundOlder := false
	if err := store.Scan(func(stream string, c Change) error {
		count++
		if stream != pairing.Stream {
			t.Fatal("wrong pairing")
		}
		if c.ID == older.ID {
			foundOlder = true
			if c.Start != older.Start {
				t.Error("older sample date changed")
			}
		}
		if c.Type == "bodyMass" && strings.TrimSpace(string(c.Value)) != "71.6" {
			t.Fatalf("correction missing: %s", c.Value)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 9 || !foundOlder {
		t.Fatalf("got %d records, older sample present: %t", count, foundOlder)
	}
	if err := store.Revoke(pairing.Stream); err != nil {
		t.Fatal(err)
	}
	post(second, "/v0/batches", pairing.Token, batch2, 401)
}

func TestInterruptedUploadLeavesSequenceAvailable(t *testing.T) {
	store := Store(filepath.Join(t.TempDir(), "local", "health.db"))
	stream, token, err := store.Pair()
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler(store, "", time.Time{})
	post := func(body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v0/batches", body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	if res := post(iotest.ErrReader(io.ErrUnexpectedEOF)); res.Code != http.StatusRequestTimeout {
		t.Fatalf("interrupted upload returned %d, want 408", res.Code)
	}
	version := Version
	batch := Batch{Version: &version, Stream: stream, Seq: 1, ID: newStream(), Changes: []Change{weightSample(1)}}
	payload, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	if res := post(bytes.NewReader(payload)); res.Code != http.StatusOK {
		t.Fatalf("complete retry returned %d, want 200", res.Code)
	}
}

func TestScanReleasesLockBeforeOutput(t *testing.T) {
	store := Store(filepath.Join(t.TempDir(), "local", "health.db"))
	stream, token, err := store.Pair()
	if err != nil {
		t.Fatal(err)
	}
	version := Version
	put := func(seq uint64, changes []Change) error {
		batch := Batch{Version: &version, Stream: stream, Seq: seq, ID: newStream(), Changes: changes}
		payload, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		_, err = store.Apply(token, payload, batch)
		return err
	}
	changes := make([]Change, 260)
	for i := range changes {
		changes[i] = weightSample(i + 1)
	}
	if err := put(1, changes); err != nil {
		t.Fatal(err)
	}
	seen := 0
	if err := store.Scan(func(gotStream string, change Change) error {
		seen++
		if gotStream != stream || change.ID != weightSample(seen).ID {
			return fmt.Errorf("unexpected record at position %d: %s", seen, change.ID)
		}
		if seen == 1 {
			if err := put(2, []Change{weightSample(261)}); err != nil {
				return fmt.Errorf("receiver could not write while scan emitted a row: %w", err)
			}
			if err := store.Revoke(stream); err != nil {
				return fmt.Errorf("could not revoke while scan emitted a row: %w", err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if seen != 261 {
		t.Fatalf("live scan saw %d rows, want 261", seen)
	}
	if err := put(3, []Change{weightSample(262)}); !errors.Is(err, ErrAuth) {
		t.Fatalf("write after revocation returned %v, want ErrAuth", err)
	}
}

func weightSample(id int) Change {
	const date = "2026-10-18T08:30:00Z"
	return Change{
		Op: "put", Type: "bodyMass", ID: fmt.Sprintf("00000000-0000-4000-8000-%012x", id),
		Start: date, End: date, Source: "source-1", Unit: "kg", Value: json.RawMessage("71.6"),
	}
}
