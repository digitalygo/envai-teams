package usage

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
)

type Spool struct {
	dir     string
	mu      sync.Mutex
	readers map[string]*os.File
}

var spoolName = regexp.MustCompile(`^[a-z]+_[A-Za-z0-9_-]+$`)

func NewSpool(dir string) (*Spool, error) {
	if dir == "" || !filepath.IsAbs(dir) {
		return nil, errors.New("usage: absolute durable spool directory required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("usage: spool requires private directory")
	}
	s := &Spool{dir: dir, readers: map[string]*os.File{}}
	key := "probe_" + ID("ready_")
	if err = s.Put(key, struct{}{}); err != nil {
		return nil, err
	}
	if err = s.Delete(key); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Spool) lock() (func(), error) {
	s.mu.Lock()
	file, err := os.OpenFile(filepath.Join(s.dir, ".lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		_ = file.Close()
		s.mu.Unlock()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN); _ = file.Close(); s.mu.Unlock() }, nil
}
func (s *Spool) Put(key string, value any) error {
	if !spoolName.MatchString(key) {
		return errors.New("usage: invalid spool key")
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	file, err := os.CreateTemp(s.dir, ".pending-")
	if err != nil {
		return err
	}
	name := file.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err = file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(name, filepath.Join(s.dir, key+".json")); err != nil {
		return err
	}
	return syncDirectory(s.dir)
}
func (s *Spool) Delete(key string) error                      { return s.remove(key, nil, false) }
func (s *Spool) DeleteIf(key string, expected []byte) error   { return s.remove(key, expected, false) }
func (s *Spool) Quarantine(key string, expected []byte) error { return s.remove(key, expected, true) }
func (s *Spool) remove(key string, expected []byte, quarantine bool) error {
	if !spoolName.MatchString(key) {
		return errors.New("usage: invalid spool key")
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	path := filepath.Join(s.dir, key+".json")
	if expected != nil {
		current, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !bytes.Equal(current, expected) {
			return nil
		}
	}
	if quarantine {
		err = os.Rename(path, filepath.Join(s.dir, ".rejected-"+key+"-"+ID("")))
	} else {
		err = os.Remove(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDirectory(s.dir)
}
func (s *Spool) Entries(prefix string) (map[string]json.RawMessage, error) {
	if !regexp.MustCompile(`^[a-z]+$`).MatchString(prefix) {
		return nil, errors.New("usage: invalid spool prefix")
	}
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	dir := s.readers[prefix]
	if dir == nil {
		dir, err = os.Open(s.dir)
		if err != nil {
			return nil, err
		}
		s.readers[prefix] = dir
	}
	result := map[string]json.RawMessage{}
	var failures error
	for len(result) < 100 {
		entries, err := dir.ReadDir(100)
		if err != nil && !errors.Is(err, io.EOF) {
			return result, err
		}
		if len(entries) == 0 {
			_ = dir.Close()
			delete(s.readers, prefix)
			break
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".pending-") {
				if err = os.Remove(filepath.Join(s.dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
					failures = errors.Join(failures, err)
				}
				continue
			}
			if !strings.HasPrefix(entry.Name(), prefix+"_") || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			key := strings.TrimSuffix(entry.Name(), ".json")
			if !spoolName.MatchString(key) {
				continue
			}
			path := filepath.Join(s.dir, entry.Name())
			info, e := os.Lstat(path)
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			if e != nil {
				return result, e
			}
			if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
				if e = os.Rename(path, filepath.Join(s.dir, ".rejected-"+entry.Name()+"-"+ID(""))); e != nil {
					return result, e
				}
				failures = errors.Join(failures, errors.New("usage: invalid spool entry quarantined"))
				continue
			}
			data, e := os.ReadFile(path)
			if e != nil {
				return result, e
			}
			result[key] = data
		}
	}
	if failures != nil {
		_ = syncDirectory(s.dir)
	}
	return result, failures
}
func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return dir.Sync()
}

func (s *Spool) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, file := range s.readers {
		_ = file.Close()
		delete(s.readers, key)
	}
}

func (s *Spool) Entry(key string) (json.RawMessage, error) {
	if !spoolName.MatchString(key) {
		return nil, errors.New("usage: invalid spool key")
	}
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	path := filepath.Join(s.dir, key+".json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("usage: invalid spool entry")
	}
	return os.ReadFile(path)
}
