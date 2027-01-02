package panel

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"lsc-smart-connect-device-manager/internal/device"
)

type nameStore struct {
	mu        sync.RWMutex
	path      string
	overrides map[string]string
}

func openNames(dir string) (*nameStore, error) {
	s := &nameStore{path: filepath.Join(dir, "panel", "device-names.json"), overrides: make(map[string]string)}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &s.overrides); err != nil {
		return nil, err
	}
	if s.overrides == nil {
		return nil, errors.New("invalid device names")
	}
	return s, nil
}

func (s *nameStore) save(key, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.overrides)
	if name == "" {
		delete(next, key)
	} else {
		next[key] = name
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err = writePanelFile(s.path, data); err != nil {
		return err
	}
	s.overrides = next
	return nil
}

func writePanelFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	var err error
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".panel-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	return nil
}

type heading struct {
	device.Ref
	Name  string
	Admin bool
}

func (app *web) heading(r *http.Request, target device.Ref) heading {
	names := app.names.Plugs
	if target.Kind == device.Light {
		names = app.names.Lights
	}
	name := displayName(names, target.ID)
	if s := app.overrides; s != nil {
		s.mu.RLock()
		override := s.overrides[string(target.Kind)+"/"+target.ID]
		s.mu.RUnlock()
		if override != "" {
			name = override
		}
	}
	u := currentUser(r)
	return heading{target, name, u != nil && u.admin}
}

func (app *web) rename(w http.ResponseWriter, r *http.Request, kind device.Kind) {
	if u := currentUser(r); u == nil || !u.admin {
		http.Error(w, "Administrator access required", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil || len(r.PostForm["name"]) != 1 {
		http.Error(w, "Invalid name form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostForm.Get("name"))
	if r.PostForm.Get("reset") == "yes" {
		name = ""
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		http.Error(w, "Use up to 64 characters on one line.", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	if err := app.overrides.save(string(kind)+"/"+id, name); err != nil {
		http.Error(w, "Could not save device name. Check panel storage.", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
