package health

import (
	"crypto/tls"
	"crypto/x509"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.octolab.org/toolset/indexit/internal/command/apple/health/internal/syncstore"
)

func TestDashboardPairingLifecycle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	store, err := healthStore()
	if err != nil {
		t.Fatal(err)
	}
	d := &healthDashboard{ctx: t.Context(), store: store, csrf: syncstore.Secret()}
	t.Cleanup(d.stop)
	address := netip.MustParseAddrPort("127.0.0.1:0")
	if err := d.start(address, true); err != nil {
		t.Fatal(err)
	}
	if saved, err := store.DashboardAddress(); err != nil || saved != address.Addr() {
		t.Fatalf("saved address %v: %v", saved, err)
	}
	receiver := d.current()
	if token, _ := receiver.invitation.Current(); token != "" {
		t.Fatal("standby unexpectedly opened pairing")
	}
	first, _ := receiver.invitation.Issue()

	do := func(method, path string, fields url.Values, site string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, "http://indexit.localhost"+path, strings.NewReader(fields.Encode()))
		r.Header.Set("Sec-Fetch-Site", site)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		http.NewCrossOriginProtection().Handler(http.HandlerFunc(d.serve)).ServeHTTP(w, r)
		return w
	}
	form := url.Values{"csrf": {d.csrf}, "action": {"pair"}}
	if w := do(http.MethodPost, healthPage, form, "cross-site"); w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin action returned %d", w.Code)
	}
	if token, _ := receiver.invitation.Current(); token != first {
		t.Fatal("cross-origin action changed the invitation")
	}
	if w := do(http.MethodPost, healthPage, url.Values{"action": {"pair"}}, "same-origin"); w.Code != http.StatusForbidden {
		t.Fatalf("action without the dashboard token returned %d", w.Code)
	}
	if w := do(http.MethodPost, healthPage, form, "same-origin"); w.Code != http.StatusSeeOther {
		t.Fatalf("renewing QR returned %d", w.Code)
	}
	current, _ := receiver.invitation.Current()
	if current == first || current == "" {
		t.Fatal("new invitation expected")
	}
	w := do(http.MethodGet, healthPage+"qr", nil, "same-origin")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected QR response: %d", w.Code)
	}
	if _, err := png.Decode(w.Body); err != nil {
		t.Fatal(err)
	}

	cfg, _, err := store.TLS(address.Addr())
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cfg.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots},
	}}
	t.Cleanup(client.CloseIdleConnections)
	pair := func(token string, want int) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, receiver.origin+"/v0/pair", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("pairing status %d, want %d", resp.StatusCode, want)
		}
	}
	pair(first, http.StatusUnauthorized)
	pair(current, http.StatusCreated)
	if w := do(http.MethodGet, healthPage+"qr", nil, "same-origin"); w.Code != http.StatusGone {
		t.Fatalf("consumed QR returned %d", w.Code)
	}
	form.Set("action", "disable")
	if w := do(http.MethodPost, healthPage, form, "same-origin"); w.Code != http.StatusSeeOther || d.current() != nil {
		t.Fatalf("disabling receiver returned %d", w.Code)
	}
	if saved, err := store.DashboardAddress(); err != nil || saved.IsValid() {
		t.Fatalf("disabled receiver left a saved address %v: %v", saved, err)
	}
}
