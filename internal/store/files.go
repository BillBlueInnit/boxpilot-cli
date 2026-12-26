package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

type Store struct{ Dir string }

func Open(path string) (Store, error) {
	if path == "" {
		path = os.Getenv("BOXPILOT_CLI_DATA_DIR")
	}
	if path == "" {
		exe, _ := os.Executable()
		dir := filepath.Join(filepath.Dir(exe), "data")
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			path = dir
		}
	}
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return Store{}, err
		}
		path = filepath.Join(dir, "boxpilot-cli")
	}
	abs, err := filepath.Abs(path)
	if err != nil || filepath.Dir(abs) == abs {
		return Store{}, errors.New("invalid data directory")
	}
	return Store{abs}, nil
}

func (s Store) Path(name string) string { return filepath.Join(s.Dir, filepath.FromSlash(name)) }

func (s Store) Read(name string) ([]byte, error) { return os.ReadFile(s.Path(name)) }

func (s Store) Write(name string, b []byte) error { return Atomic(s.Path(name), b, 0600) }

func Atomic(path string, b []byte, mode os.FileMode) error {
	d := filepath.Dir(path)
	if e := os.MkdirAll(d, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(d, ".bp-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(mode); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}

func (s Store) JSON(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return s.Write(name, append(b, '\n'))
}

func Decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}

func (s Store) Load() (model.Profile, error) {
	var p model.Profile
	b, e := s.Read("settings.json")
	if e != nil {
		return p, e
	}
	if e = Decode(b, &p); e != nil {
		return p, fmt.Errorf("settings.json unreadable, original retained: %w", e)
	}
	return p, p.Validate()
}

func (s Store) Lock() (func(), error) {
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return nil, err
	}
	f, e := os.OpenFile(s.Path(".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = lock(f); e != nil {
		f.Close()
		return nil, fmt.Errorf("instance busy: %w", e)
	}
	return func() { f.Close() }, nil
}
