package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type shellySensor struct {
	URL  string `json:"url"`
	Zone int    `json:"zone,omitempty"`
}

func (s shellySensor) valid(name string) bool {
	u, err := url.Parse(s.URL)
	return strings.TrimSpace(name) != "" && s.Zone >= 0 && err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}

var shellyHTTP = &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s shellySensor) present(ctx context.Context) (bool, error) {
	zone := s.Zone
	if zone == 0 {
		zone = 200
	}
	endpoint := fmt.Sprintf("%s/rpc/PresenceZone.GetStatus?id=%d", strings.TrimSuffix(s.URL, "/"), zone)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, err
	}
	resp, err := shellyHTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("Shelly HTTP %d", resp.StatusCode)
	}
	var status struct {
		Value *bool `json:"value"`
		ID    int   `json:"id"`
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil || json.Unmarshal(data, &status) != nil || status.ID != zone || status.Value == nil {
		return false, errors.New("invalid Shelly zone status")
	}
	return *status.Value, nil
}
