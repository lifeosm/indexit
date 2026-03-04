package health

import (
	"crypto/tls"
	"encoding/json"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"go.octolab.org/toolset/indexit/internal/command/apple/health/internal/syncstore"
)

// TestOctopusInterop runs the actual Swift transport against the current Go
// receiver. Set INDEXIT_OCTOPUS_IOS to the Octopus checkout's ios directory.
func TestOctopusInterop(t *testing.T) {
	ios := os.Getenv("INDEXIT_OCTOPUS_IOS")
	if runtime.GOOS != "darwin" || ios == "" {
		t.Skip("set INDEXIT_OCTOPUS_IOS on macOS to run the Swift integration test")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "receiver-smoke")
	args := []string{"swiftc", "-swift-version", "6"}
	for _, path := range []string{"Octopus/History.swift", "Octopus/Pairing.swift", "Octopus/Outbox.swift", "Tests/ReceiverSmoke.swift"} {
		args = append(args, filepath.Join(ios, path))
	}
	args = append(args, "-o", binary)
	if output, err := exec.CommandContext(t.Context(), "xcrun", args...).CombinedOutput(); err != nil {
		t.Fatalf("compile Swift transport: %v\n%s", err, output)
	}
	db := syncstore.Store(filepath.Join(dir, "private", "sync.db"))
	config, pin, err := db.TLS(netip.MustParseAddr("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	secret := syncstore.Secret()
	server := httptest.NewUnstartedServer(syncstore.Handler(db, secret, time.Now().Add(time.Minute)))
	server.TLS = config.Clone()
	server.TLS.MinVersion = tls.VersionTLS13
	server.StartTLS()
	defer server.Close()

	invitation := filepath.Join(dir, "invitation.json")
	data, err := json.Marshal(syncstore.Invitation{Version: syncstore.Version, URL: server.URL, Fingerprint: pin, Invitation: secret})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(invitation, data, 0600); err != nil {
		t.Fatal(err)
	}
	fixture := "internal/syncstore/testdata/exchange.json"
	if output, err := exec.CommandContext(t.Context(), binary, invitation, fixture).CombinedOutput(); err != nil {
		t.Fatalf("run Swift transport: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}

	var count, weights, offsets int
	err = scanSynced(t.Context(), db, filters{}, func(s sample) error {
		count++
		if s.Metric == "BodyMass" {
			weights++
			if s.Value != "71.6" || s.Unit != "kg" {
				t.Errorf("replacement weight = %s %s", s.Value, s.Unit)
			}
		}
		if s.Extra["time_zone"] == "Europe/Moscow" {
			offsets++
			if _, err := time.Parse(time.RFC3339Nano, s.Start); err != nil {
				t.Errorf("offset sample time: %v", err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 9 || weights != 1 || offsets != 1 {
		t.Fatalf("received %d samples, %d weight samples and %d with a historical zone", count, weights, offsets)
	}
}
