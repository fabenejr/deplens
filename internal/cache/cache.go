// Package cache stores fetched texts and AI results on disk, under the user's
// cache directory, so repeated explanations cost no network and no tokens.
// Entries are JSON files named by the SHA-256 of their key.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Dir is a cache directory. The zero value and a nil *Dir cache nothing.
type Dir struct {
	path string
	now  func() time.Time
}

// maxEntry bounds one cached value.
const maxEntry = 64 << 20

// Default returns the cache under os.UserCacheDir()/deplens, or a disabled
// cache when there is none.
func Default() *Dir {
	base, err := os.UserCacheDir()
	if err != nil {
		return nil
	}
	return New(filepath.Join(base, "deplens"))
}

// New returns a cache rooted at path; the directory is created on first write.
func New(path string) *Dir { return &Dir{path: path, now: time.Now} }

type entry struct {
	Stored time.Time       `json:"stored"`
	Value  json.RawMessage `json:"value"`
}

func (d *Dir) file(ns, key string) string {
	sum := sha256.Sum256([]byte(ns + "\x00" + key))
	return filepath.Join(d.path, ns, hex.EncodeToString(sum[:])+".json")
}

// Get decodes the value stored under (ns, key) into v. maxAge <= 0 means the
// entry never expires (for immutable things such as a published version).
func (d *Dir) Get(ns, key string, maxAge time.Duration, v any) bool {
	_, ok := d.GetStored(ns, key, maxAge, v)
	return ok
}

// GetStored is Get that also says when the value was stored.
func (d *Dir) GetStored(ns, key string, maxAge time.Duration, v any) (time.Time, bool) {
	var none time.Time
	if d == nil || d.path == "" {
		return none, false
	}
	f := d.file(ns, key)
	info, err := os.Stat(f)
	if err != nil || info.Size() > maxEntry {
		return none, false
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return none, false
	}
	var e entry
	if json.Unmarshal(b, &e) != nil {
		return none, false
	}
	if maxAge > 0 && d.now().Sub(e.Stored) > maxAge {
		return none, false
	}
	return e.Stored, json.Unmarshal(e.Value, v) == nil
}

// Put stores v under (ns, key). Failures are ignored by callers: a cache
// that cannot be written only makes deplens slower.
func (d *Dir) Put(ns, key string, v any) error {
	if d == nil || d.path == "" {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b, err := json.Marshal(entry{Stored: d.now(), Value: raw})
	if err != nil {
		return err
	}
	if len(b) > maxEntry {
		return errors.New("cache entry too large")
	}
	f := d.file(ns, key)
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f), ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), f); err != nil {
		_ = os.Remove(tmp.Name())
		if errors.Is(err, fs.ErrExist) {
			return nil
		}
		return err
	}
	return nil
}
