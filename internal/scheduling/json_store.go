package scheduling

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"lsc-smart-connect-device-manager/internal/device"
)

// jsonRepository handles the on-disk format and atomic replacement of files.
type jsonRepository struct {
	directory string
}

// persistedEntry preserves the original per-device JSON schema at the I/O boundary.
type persistedEntry struct {
	PlugID  string `json:"plug_id,omitempty"`
	LightID string `json:"light_id,omitempty"`
	Rule
	Paused  bool   `json:"paused,omitempty"`
	LastOn  string `json:"last_on_attempt,omitempty"`
	LastOff string `json:"last_off_attempt,omitempty"`
}

func (p persistedEntry) entry() (Entry, error) {
	target := device.Ref{ID: p.PlugID, Kind: device.Plug}
	if p.LightID != "" {
		target = device.Ref{ID: p.LightID, Kind: device.Light}
	}
	if (p.PlugID != "" && p.LightID != "") || !device.ValidID(target.ID) {
		return Entry{}, errors.New("invalid device ID")
	}
	return Entry{Target: target, Rule: p.Rule, Paused: p.Paused, LastOn: p.LastOn, LastOff: p.LastOff}, nil
}

func persisted(entry Entry) persistedEntry {
	p := persistedEntry{Rule: entry.Rule, Paused: entry.Paused, LastOn: entry.LastOn, LastOff: entry.LastOff}
	if entry.Target.Kind == device.Light {
		p.LightID = entry.Target.ID
	} else {
		p.PlugID = entry.Target.ID
	}
	return p
}

func (r jsonRepository) load() ([]Entry, error) {
	files, err := os.ReadDir(r.directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(r.directory, file.Name()))
		if err != nil {
			return nil, err
		}
		var stored persistedEntry
		if err := json.Unmarshal(data, &stored); err != nil {
			return nil, fmt.Errorf("invalid schedule in %s: %w", file.Name(), err)
		}
		entry, err := stored.entry()
		target := entry.Target
		if err != nil || file.Name() != scheduleFilename(target) {
			return nil, fmt.Errorf("invalid device ID in schedule file %s", file.Name())
		}
		if err := entry.Validate(); err != nil {
			return nil, fmt.Errorf("invalid schedule for %s/%s: %w", target.Kind, target.ID, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func scheduleFilename(target device.Ref) string {
	// IDs are case sensitive and can include names reserved by Windows.
	name := hex.EncodeToString([]byte(target.ID)) + ".json"
	if target.Kind == device.Light {
		return "light-" + name
	}
	return name
}

func (r jsonRepository) save(entry Entry) error {
	if err := os.MkdirAll(r.directory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(r.directory, ".schedule-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(persisted(entry))
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(r.directory, scheduleFilename(entry.Target)))
}
