package scheduling

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"lsc-smart-connect-device-manager/internal/device"
)

func TestJSONRepositoryPreservesLegacyFormat(t *testing.T) {
	directory := t.TempDir()
	// Use literal existing filenames and fields, independent of the writer.
	fixtures := map[string]string{
		"4465736b.json":       `{"plug_id":"Desk","on_mode":"time","on_time":"17:00","off_time":"22:00","paused":true,"last_on_attempt":"2026-11-19T17:00","last_off_attempt":"2026-11-18T22:00"}`,
		"light-4465736b.json": `{"light_id":"Desk","on_mode":"sunset","off_time":"23:00"}`,
	}
	for name, data := range fixtures {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	repo := jsonRepository{directory: directory}
	entries, err := repo.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("loaded %d entries, want 2", len(entries))
	}
	for _, entry := range entries {
		name := "4465736b.json"
		if entry.Target.Kind == device.Light {
			name = "light-4465736b.json"
		}
		if err := repo.save(entry); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			t.Fatal(err)
		}
		var got, want map[string]any
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(fixtures[name]), &want); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Fatalf("%s: saved fields %v, want %v", name, got, want)
		}
		for key, value := range want {
			if got[key] != value {
				t.Errorf("%s: field %s = %v, want %v", name, key, got[key], value)
			}
		}
	}
}

func TestJSONRepositoryRejectsInvalidIdentity(t *testing.T) {
	for _, data := range []string{
		`{"plug_id":"desk","light_id":"desk"}`,
		`{"on_mode":"sunset"}`,
		`{"plug_id":"../desk"}`,
		`{"light_id":"desk"}`, // A light cannot use a plug filename.
	} {
		t.Run(data, func(t *testing.T) {
			directory := t.TempDir()
			if err := os.WriteFile(filepath.Join(directory, "6465736b.json"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := (jsonRepository{directory: directory}).load(); err == nil {
				t.Fatal("accepted an invalid persisted identity")
			}
		})
	}
}
