package syncstore

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

func equalSecret(a, b []byte) bool { return len(a) != 0 && subtle.ConstantTimeCompare(a, b) == 1 }

type Invitation struct {
	Version     int    `json:"version"`
	URL         string `json:"url"`
	Fingerprint string `json:"fingerprint"`
	Invitation  string `json:"invitation"`
}

type Pairing struct {
	Version int    `json:"version"`
	Stream  string `json:"stream"`
	Token   string `json:"token"`
}

type certificate struct {
	DER []byte
	Key []byte
}

func (s Store) TLS(addr netip.Addr) (*tls.Config, string, error) {
	var saved certificate
	identityKey := append([]byte("tls/"), addr.String()...)
	err := s.transaction(true, func(tx *bolt.Tx) error {
		meta, err := tx.CreateBucketIfNotExists(metadata)
		if err != nil {
			return err
		}
		if value := meta.Get(identityKey); value != nil {
			if err := json.Unmarshal(value, &saved); err != nil {
				return err
			}
			leaf, err := x509.ParseCertificate(saved.DER)
			if err != nil {
				return err
			}
			if time.Now().Before(leaf.NotAfter) {
				return nil
			}
		}
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		now := time.Now()
		cert := &x509.Certificate{
			SerialNumber: new(big.Int).SetBytes(random(16)),
			Subject:      pkix.Name{CommonName: "indexit Health"},
			NotBefore:    now.Add(-5 * time.Minute), NotAfter: now.Add(365 * 24 * time.Hour),
			IPAddresses: []net.IP{net.IP(addr.AsSlice())},
			KeyUsage:    x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
		if err != nil {
			return err
		}
		private, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return err
		}
		saved = certificate{der, private}
		value, err := json.Marshal(saved)
		if err != nil {
			return err
		}
		return meta.Put(identityKey, value)
	})
	if err != nil {
		return nil, "", err
	}
	private, err := x509.ParsePKCS8PrivateKey(saved.Key)
	if err != nil {
		return nil, "", err
	}
	key, ok := private.(*ecdsa.PrivateKey)
	if !ok {
		return nil, "", errors.New("invalid stored TLS key type")
	}
	hash := sha256.Sum256(saved.DER)
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{{Certificate: [][]byte{saved.DER}, PrivateKey: key}},
	}
	return cfg, hex.EncodeToString(hash[:]), nil
}

// Invitations holds the one active invitation for a receiver.
type Invitations struct {
	mu      sync.Mutex
	token   string
	expires time.Time
}

func (i *Invitations) Issue() (string, time.Time) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.token, i.expires = Secret(), time.Now().Add(5*time.Minute)
	return i.token, i.expires
}

func (i *Invitations) Current() (string, time.Time) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if time.Now().After(i.expires) {
		return "", time.Time{}
	}
	return i.token, i.expires
}

func Handler(s Store, invitation string, expires time.Time) http.Handler {
	return (&Invitations{token: invitation, expires: expires}).Handler(s)
}

func (i *Invitations) Handler(s Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v0/pair", func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 {
			http.Error(w, "expected empty body", http.StatusBadRequest)
			return
		}
		i.mu.Lock()
		defer i.mu.Unlock()
		if time.Now().After(i.expires) || !equalSecret([]byte(i.token), []byte(bearer(r))) {
			http.Error(w, "pairing rejected", http.StatusUnauthorized)
			return
		}
		stream, token, err := s.Pair()
		if err != nil {
			http.Error(w, "pairing unavailable", http.StatusServiceUnavailable)
			return
		}
		i.token = ""
		respond(w, http.StatusCreated, Pairing{Version, stream, token})
	})
	mux.HandleFunc("POST /v0/batches", func(w http.ResponseWriter, r *http.Request) {
		token := bearer(r)
		if len(token) != 43 {
			http.Error(w, "pairing required", http.StatusUnauthorized)
			return
		}
		content, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || content != "application/json" {
			http.Error(w, "expected application/json", http.StatusBadRequest)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBytes))
		if err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				http.Error(w, "batch too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "batch upload interrupted; retry the same batch", http.StatusRequestTimeout)
			return
		}
		var batch Batch
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&batch) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid batch JSON", http.StatusBadRequest)
			return
		}
		receipt, err := s.Apply(token, data, batch)
		switch {
		case err == nil:
			respond(w, http.StatusOK, receipt)
		case errors.Is(err, ErrAuth):
			http.Error(w, "pairing rejected", http.StatusUnauthorized)
		case errors.Is(err, ErrInvalid):
			http.Error(w, "invalid batch", http.StatusBadRequest)
		case errors.Is(err, ErrConflict):
			http.Error(w, "batch conflict", http.StatusConflict)
		default:
			http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		}
	})
	return mux
}

func bearer(r *http.Request) string {
	t, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return t
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
