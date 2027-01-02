package panel

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const presenceTTL = 45 * time.Second

//go:embed shelly-presence.js
var scriptSource string

type registration struct {
	IP     string
	Zone   int
	Digest string
}
type signal struct {
	seen    time.Time
	present bool
}

// Sensors stores only token digests. Presence always starts unknown after a restart.
type Sensors struct {
	mu            sync.Mutex
	path, address string
	devices       map[string]registration
	expiry        map[string]*time.Timer
	signals       map[string]signal
	changes       chan struct{}
}

func OpenSensors(dir, address string) (*Sensors, error) {
	s := &Sensors{
		path:    filepath.Join(dir, "panel", "presence.json"),
		address: address,
		devices: make(map[string]registration),
		signals: make(map[string]signal),
		expiry:  make(map[string]*time.Timer),
		changes: make(chan struct{}, 1),
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(data, &s.devices) != nil || s.devices == nil {
		return nil, errors.New("invalid presence registry")
	}
	for name, d := range s.devices {
		hash, err := hex.DecodeString(d.Digest)
		if err != nil || len(hash) != sha256.Size || !validSensor(name, d) {
			return nil, errors.New("invalid presence registration")
		}
	}
	return s, nil
}

func validSensor(name string, d registration) bool {
	ip, err := netip.ParseAddr(d.IP)
	return err == nil && ip.IsGlobalUnicast() && name != "" && len(name) <= 100 && strings.TrimSpace(name) == name && strings.IndexFunc(name, unicode.IsControl) < 0 && d.Zone >= 200 && d.Zone <= 299
}

func (s *Sensors) Changes() <-chan struct{} { return s.changes }
func (s *Sensors) notify() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}
func (s *Sensors) Present(name string) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.devices[name]
	v := s.signals[name]
	return v.present && time.Since(v.seen) < presenceTTL, ok
}
func (app *web) sensorNames() []string {
	if app.hooks == nil {
		return app.sensors
	}
	s := app.hooks
	s.mu.Lock()
	defer s.mu.Unlock()
	result := slices.Clone(app.sensors)
	result = append(result, slices.Collect(maps.Keys(s.devices))...)
	slices.Sort(result)
	return result
}

func (s *Sensors) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /presence", s.receive)
	return mux
}

func (s *Sensors) receive(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		http.Error(w, "Unauthorized", 401)
		return
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	var event struct {
		Present *bool `json:"present"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
	dec.DisallowUnknownFields()
	if dec.Decode(&event) != nil || event.Present == nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid event", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, d := range s.devices {
		if d.Digest != hash {
			continue
		}
		now := time.Now()
		old := s.signals[name]
		s.signals[name] = signal{now, *event.Present}
		if timer := s.expiry[name]; timer != nil {
			timer.Stop()
		}
		if *event.Present {
			s.expiry[name] = time.AfterFunc(presenceTTL, s.notify)
		}
		if old.present != *event.Present || (old.present && now.Sub(old.seen) >= presenceTTL) {
			s.notify()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Error(w, "Unauthorized", 401)
}

func (s *Sensors) register(name string, d registration, rotate bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, exists := s.devices[name]
	if rotate {
		if !exists {
			return "", errors.New("Unknown sensor.")
		}
		d = old
	} else if exists || !validSensor(name, d) {
		return "", errors.New("Check the unique sensor name, IP and zone (200-299).")
	}
	token := rand.Text()
	d.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	next := maps.Clone(s.devices)
	next[name] = d
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return "", err
	}
	if err = writePanelFile(s.path, data); err != nil {
		return "", errors.New("Cannot save sensor registry.")
	}
	s.devices = next
	if timer := s.expiry[name]; timer != nil {
		timer.Stop()
		delete(s.expiry, name)
	}
	delete(s.signals, name)
	s.notify()
	script := strings.NewReplacer("MANAGER_ADDRESS", s.address, "SENSOR_TOKEN", token, "presencezone:200", fmt.Sprintf("presencezone:%d", d.Zone)).Replace(scriptSource)
	return script, nil
}

type sensorRow struct {
	Name, IP, State, Last string
	Zone                  int
}

func (s *Sensors) rows() []sensorRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rows []sensorRow
	for _, name := range slices.Sorted(maps.Keys(s.devices)) {
		d := s.devices[name]
		v := s.signals[name]
		row := sensorRow{name, d.IP, "Waiting for signal", "Never", d.Zone}
		if !v.seen.IsZero() {
			age := time.Since(v.seen)
			row.Last = age.Truncate(time.Second).String() + " ago"
			switch {
			case age >= 6*time.Minute:
				row.State = "Offline"
			case v.present && age >= presenceTTL:
				row.State = "Presence expired"
			case v.present:
				row.State = "Present"
			default:
				row.State = "Empty"
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func canManageSensors(r *http.Request) bool {
	u := currentUser(r)
	return u == nil || u.admin
}

func (app *web) manageSensors(w http.ResponseWriter, r *http.Request) {
	if !canManageSensors(r) {
		http.Error(w, "Forbidden", 403)
		return
	}
	s := app.hooks
	if r.URL.Path == "/sensors/status" {
		render(w, "sensor-status", s.rows())
		return
	}
	data := struct {
		Rows                   []sensorRow
		Address, Script, Error string
	}{Address: s.address}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		if s.address == "" || r.ParseForm() != nil {
			http.Error(w, "Configure presence_listen first", 400)
			return
		}
		name := strings.TrimSpace(r.PostForm.Get("name"))
		zone, _ := strconv.Atoi(r.PostForm.Get("zone"))
		if slices.Contains(app.sensors, name) {
			data.Error = "Name already used by a polling sensor."
		} else {
			script, err := s.register(name, registration{IP: r.PostForm.Get("ip"), Zone: zone}, r.PostForm.Get("action") == "rotate")
			if err != nil {
				data.Error = err.Error()
			} else {
				data.Script = script
			}
		}
	}
	data.Rows = s.rows()
	render(w, "sensors", data)
}
