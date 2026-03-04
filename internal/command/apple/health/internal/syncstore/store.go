package syncstore

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	bolt "go.etcd.io/bbolt"
)

type Store string

var (
	clients    = []byte("clients")
	metadata   = []byte("metadata")
	rows       = []byte("rows")
	receipts   = []byte("receipts")
	batches    = []byte("batches")
	position   = []byte("position")
	credential = []byte("credential")
)

func (s Store) transaction(write bool, change func(*bolt.Tx) error) error {
	dir := filepath.Dir(string(s))
	if write {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	if info, err := os.Lstat(dir); err != nil {
		return err
	} else if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("health store directory must be private (0700)")
	}
	if info, err := os.Lstat(string(s)); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return errors.New("health store must be a private regular file (0600)")
		}
	} else if !errors.Is(err, os.ErrNotExist) || !write {
		return err
	}
	db, err := bolt.Open(string(s), 0600, &bolt.Options{ReadOnly: !write, Timeout: 3 * time.Second})
	if err != nil {
		return err
	}
	defer db.Close()
	if write {
		return db.Update(change)
	}
	return db.View(change)
}

var dashboardAddress = []byte("dashboard-address")

// DashboardAddress returns the address explicitly approved in the local dashboard.
func (s Store) DashboardAddress() (netip.Addr, error) {
	var address netip.Addr
	err := s.transaction(false, func(tx *bolt.Tx) error {
		meta := tx.Bucket(metadata)
		if meta == nil || meta.Get(dashboardAddress) == nil {
			return nil
		}
		var err error
		address, err = netip.ParseAddr(string(meta.Get(dashboardAddress)))
		return err
	})
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return address, err
}

// SetDashboardAddress remembers the approved address; a zero address disables it.
func (s Store) SetDashboardAddress(address netip.Addr) error {
	return s.transaction(true, func(tx *bolt.Tx) error {
		meta, err := tx.CreateBucketIfNotExists(metadata)
		if err != nil {
			return err
		}
		if !address.IsValid() {
			return meta.Delete(dashboardAddress)
		}
		return meta.Put(dashboardAddress, []byte(address.String()))
	})
}

func Secret() string { return base64.RawURLEncoding.EncodeToString(random(32)) }

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func newStream() string {
	b := random(16)
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	id := hex.EncodeToString(b)
	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
}

func (s Store) Pair() (string, string, error) {
	stream, token := newStream(), Secret()
	hash := sha256.Sum256([]byte(token))
	err := s.transaction(true, func(tx *bolt.Tx) error {
		root, err := tx.CreateBucketIfNotExists(clients)
		if err != nil {
			return err
		}
		client, err := root.CreateBucket([]byte(stream))
		if err != nil {
			return err
		}
		for _, b := range [][]byte{rows, receipts, batches} {
			if _, err := client.CreateBucket(b); err != nil {
				return err
			}
		}
		return client.Put(credential, hash[:])
	})
	return stream, token, err
}

func (s Store) Revoke(stream string) error {
	return s.transaction(true, func(tx *bolt.Tx) error {
		b := clientBucket(tx, stream)
		if b == nil {
			return ErrAuth
		}
		return b.Delete(credential)
	})
}

func clientBucket(tx *bolt.Tx, stream string) *bolt.Bucket {
	if root := tx.Bucket(clients); root != nil {
		return root.Bucket([]byte(stream))
	}
	return nil
}

func (s Store) Apply(token string, payload []byte, b Batch) (Receipt, error) {
	if !b.valid() {
		return Receipt{}, ErrInvalid
	}
	result := Receipt{Version, b.Stream, b.Seq, b.ID, "committed"}
	digest := sha256.Sum256(payload)
	auth := sha256.Sum256([]byte(token))
	key := binary.BigEndian.AppendUint64(nil, b.Seq)
	err := s.transaction(true, func(tx *bolt.Tx) error {
		client := clientBucket(tx, b.Stream)
		if client == nil || !equalSecret(client.Get(credential), auth[:]) {
			return ErrAuth
		}
		accepted := client.Bucket(receipts)
		if old := accepted.Get(key); old != nil {
			if bytes.Equal(old, digest[:]) {
				return nil
			}
			return ErrConflict
		}
		seq := uint64(0)
		if p := client.Get(position); p != nil {
			seq = binary.BigEndian.Uint64(p)
		}
		used := client.Bucket(batches)
		if b.Seq != seq+1 || used.Get([]byte(b.ID)) != nil {
			return ErrConflict
		}
		records := client.Bucket(rows)
		for _, c := range b.Changes {
			k := []byte(c.Type + "/" + c.ID)
			if c.Op == "remove" {
				if err := records.Delete(k); err != nil {
					return err
				}
				continue
			}
			v, err := json.Marshal(c)
			if err != nil {
				return err
			}
			if err := records.Put(k, v); err != nil {
				return err
			}
		}
		if err := accepted.Put(key, digest[:]); err != nil {
			return err
		}
		if err := used.Put([]byte(b.ID), key); err != nil {
			return err
		}
		return client.Put(position, key)
	})
	return result, err
}

type scanPosition struct {
	stream string
	key    string
}

type scanRow struct {
	stream string
	change Change
}

// Scan reads a live view in key order. Each page releases the database lock
// before passing any results to an exporter or a potentially slow pipe.
func (s Store) Scan(emit func(stream string, c Change) error) error {
	const pageSize = 256
	var position scanPosition
	page := make([]scanRow, 0, pageSize)
	for {
		page = page[:0]
		err := s.transaction(false, func(tx *bolt.Tx) error {
			root := tx.Bucket(clients)
			if root == nil {
				return nil
			}
			streams := root.Cursor()
			for stream, _ := streams.Seek([]byte(position.stream)); stream != nil; stream, _ = streams.Next() {
				cursor := root.Bucket(stream).Bucket(rows).Cursor()
				key, value := cursor.First()
				if string(stream) == position.stream {
					key, value = cursor.Seek([]byte(position.key))
					if string(key) == position.key {
						key, value = cursor.Next()
					}
				}
				for ; key != nil; key, value = cursor.Next() {
					row := scanRow{stream: string(stream)}
					if err := json.Unmarshal(value, &row.change); err != nil {
						return fmt.Errorf("invalid stored Health sample: %w", err)
					}
					page = append(page, row)
					if len(page) == pageSize {
						position = scanPosition{row.stream, string(key)}
						return nil
					}
				}
			}
			return nil
		})
		if errors.Is(err, os.ErrNotExist) && position.stream == "" {
			return nil
		}
		if err != nil {
			return err
		}
		for _, row := range page {
			if err := emit(row.stream, row.change); err != nil {
				return err
			}
		}
		if len(page) < pageSize {
			return nil
		}
	}
}

func (s Store) Pairs(emit func(stream string, active bool) error) error {
	type pair struct {
		stream string
		active bool
	}
	var pairs []pair
	err := s.transaction(false, func(tx *bolt.Tx) error {
		root := tx.Bucket(clients)
		if root == nil {
			return nil
		}
		return root.ForEachBucket(func(stream []byte) error {
			pairs = append(pairs, pair{string(stream), root.Bucket(stream).Get(credential) != nil})
			return nil
		})
	})
	if err != nil {
		return err
	}
	for _, pair := range pairs {
		if err := emit(pair.stream, pair.active); err != nil {
			return err
		}
	}
	return nil
}
