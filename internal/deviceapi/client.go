// Package deviceapi provides an HTTP client for the separate device API.
package deviceapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

// Client communicates with the plug and light endpoints of the device API.
type Client struct {
	base   *url.URL
	token  string
	client *http.Client
}

// Timeout is the total budget for an API operation, including retries and delays,
// and the panel's shared budget for device info reads. Earlier caller deadlines win.
// The device API supports device timeouts of up to 120 seconds.
const Timeout = 125 * time.Second

const (
	apiMaxRetries = 2
	apiRetryDelay = time.Second
	plugsPath     = "plugs/"
	statePath     = "/state"
)

type relayState struct {
	RelayOn *bool  `json:"relay_on"`
	Result  string `json:"result"`
}

type lightPowerState struct {
	On     *bool  `json:"on"`
	Result string `json:"result"`
}

type apiStatusError int

func (e apiStatusError) Error() string {
	return fmt.Sprintf("The API returned HTTP %d.", e)
}

// PlugState contains power state and measurements reported by a plug.
type PlugState struct {
	ReceivedAt     time.Time `json:"received_at"`
	RelayOn        *bool     `json:"relay_on"`
	CurrentA       *float64  `json:"current_a"`
	PowerW         *float64  `json:"power_w"`
	VoltageV       *float64  `json:"voltage_v"`
	EnergyReportWh *float64  `json:"energy_report_wh"`
	Fault          *uint32   `json:"fault"`
}

// PlugSettings contains settings reported by a plug.
type PlugSettings struct {
	ReceivedAt time.Time `json:"received_at"`
	Settings   struct {
		CountdownSeconds     *int    `json:"countdown_seconds"`
		PowerOnState         *string `json:"power_on_state"`
		OverchargeProtection *bool   `json:"overcharge_protection"`
		IndicatorMode        *string `json:"indicator_mode"`
		ChildLock            *bool   `json:"child_lock"`
	} `json:"settings"`
}

// New validates the API base URL and creates a client with an optional bearer token.
func New(rawURL, token string) (*Client, error) {
	base, err := url.Parse(rawURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" ||
		base.User != nil || base.ForceQuery || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("API URL must be an HTTP(S) base URL without credentials, query, or fragment")
	}
	return &Client{
		base:  base,
		token: token,
		client: &http.Client{
			Timeout: Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// List returns validated IDs for a device kind. A missing lights endpoint is
// treated as an empty collection for compatibility with older API versions.
func (a *Client) List(ctx context.Context, kind device.Kind) ([]string, error) {
	if !kind.Valid() {
		return nil, errors.New("unsupported device kind")
	}
	var list struct {
		Plugs  []string `json:"plugs"`
		Lights []string `json:"lights"`
	}
	if err := a.request(ctx, http.MethodGet, string(kind), nil, &list); err != nil {
		if kind == device.Light && err == apiStatusError(http.StatusNotFound) {
			return nil, nil // Older API versions only serve plugs.
		}
		return nil, err
	}
	ids := list.Plugs
	if kind == device.Light {
		ids = list.Lights
	}
	for _, id := range ids {
		if !device.ValidID(id) {
			return nil, errors.New("The API returned an invalid device ID.")
		}
	}
	return ids, nil
}

// PlugState reads a plug's state and measurements.
func (a *Client) PlugState(ctx context.Context, id string) (PlugState, error) {
	var state PlugState
	if err := (device.Ref{ID: id, Kind: device.Plug}).Validate(); err != nil {
		return state, err
	}
	err := a.request(ctx, http.MethodGet, plugsPath+id+statePath, nil, &state)
	return state, err
}

// PlugSettings reads a plug's settings.
func (a *Client) PlugSettings(ctx context.Context, id string) (PlugSettings, error) {
	var settings PlugSettings
	if err := (device.Ref{ID: id, Kind: device.Plug}).Validate(); err != nil {
		return settings, err
	}
	err := a.request(ctx, http.MethodGet, plugsPath+id+"/settings", nil, &settings)
	return settings, err
}

// ReadPower reads a plug or light's power state. A nil state means it is unknown.
func (a *Client) ReadPower(ctx context.Context, target device.Ref) (*bool, error) {
	if err := target.Validate(); err != nil {
		return nil, err
	}
	if target.Kind == device.Plug {
		state, err := a.PlugState(ctx, target.ID)
		return state.RelayOn, err
	}
	var state lightPowerState
	err := a.request(ctx, http.MethodGet, "lights/"+target.ID+statePath, nil, &state)
	return state.On, err
}

func (a *Client) setRelay(ctx context.Context, id string, on bool) error {
	body := strings.NewReader(`{"on":` + strconv.FormatBool(on) + `}`)
	var state relayState
	if err := a.request(ctx, http.MethodPut, plugsPath+id+"/relay", body, &state); err != nil {
		return err
	}
	if state.Result != "confirmed" || state.RelayOn == nil || *state.RelayOn != on {
		return errors.New("The API did not confirm the requested state.")
	}
	return nil
}

// SetPower changes a plug or light's power state and requires API confirmation.
func (a *Client) SetPower(ctx context.Context, target device.Ref, on bool) error {
	if err := target.Validate(); err != nil {
		return err
	}
	if target.Kind == device.Plug {
		return a.setRelay(ctx, target.ID, on)
	}
	body := strings.NewReader(`{"on":` + strconv.FormatBool(on) + `}`)
	var state lightPowerState
	if err := a.request(ctx, http.MethodPatch, "lights/"+target.ID+statePath, body, &state); err != nil {
		return err
	}
	if state.Result != "confirmed" || state.On == nil || *state.On != on {
		return errors.New("The API did not confirm the requested state.")
	}
	return nil
}

func (a *Client) request(ctx context.Context, method, path string, body io.Reader, result any) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	var payload []byte
	var err error
	if body != nil {
		payload, err = io.ReadAll(body)
		if err != nil {
			return &RequestError{message: "Could not create the API request.", cause: err}
		}
	}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return &RequestError{message: "Could not reach the API.", cause: err}
		}
		err = a.requestOnce(ctx, method, path, payload, body != nil, result)
		if err != apiStatusError(http.StatusBadGateway) || attempt == apiMaxRetries {
			return err
		}
		timer := time.NewTimer(apiRetryDelay << attempt)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (a *Client) requestOnce(ctx context.Context, method, path string, payload []byte, hasBody bool, result any) error {
	var body io.Reader
	if hasBody {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base.JoinPath(path).String(), body)
	if err != nil {
		return &RequestError{message: "Could not create the API request.", cause: err}
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := a.client.Do(req)
	if err != nil {
		return &RequestError{message: "Could not reach the API.", cause: err}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return apiStatusError(res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(result); err != nil {
		return &RequestError{message: "The API returned an invalid response.", cause: err}
	}
	return nil
}
