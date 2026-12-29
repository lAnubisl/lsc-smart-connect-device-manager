package panel

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

const (
	sessionCookie   = "plug_web_session"
	sessionLifetime = 8 * time.Hour
)

// UserConfig defines a panel account and its permitted device IDs.
type UserConfig struct {
	Admin    bool     `json:"admin"`
	Password string   `json:"password"`
	Plugs    []string `json:"plugs"`
	Lights   []string `json:"lights"`
}

type panelUser struct {
	admin    bool
	name     string
	password string
	devices  map[device.Ref]struct{}
}

func (u *panelUser) allows(target device.Ref) bool {
	if u == nil { // Local anonymous mode.
		return true
	}
	_, allowed := u.devices[target]
	return allowed
}

type panelSession struct {
	user    *panelUser
	expires time.Time
}

type authenticator struct {
	users    map[string]*panelUser
	mu       sync.Mutex
	sessions map[string]panelSession
}

func newAuthenticator(users map[string]UserConfig) (*authenticator, error) {
	a := &authenticator{
		users:    make(map[string]*panelUser),
		sessions: make(map[string]panelSession),
	}
	for name, settings := range users {
		if !device.ValidID(name) {
			return nil, errors.New("invalid panel username")
		}
		if settings.Password == "" {
			return nil, fmt.Errorf("missing password for panel user %s", name)
		}
		user := &panelUser{admin: settings.Admin, name: name, password: settings.Password, devices: make(map[device.Ref]struct{})}
		for kind, ids := range map[device.Kind][]string{device.Plug: settings.Plugs, device.Light: settings.Lights} {
			for _, id := range ids {
				if !device.ValidID(id) {
					return nil, fmt.Errorf("invalid ID in %s for panel user %s", kind, name)
				}
				user.devices[device.Ref{ID: id, Kind: kind}] = struct{}{}
			}
		}
		a.users[name] = user
	}
	return a, nil
}

type panelUserKey struct{}

func currentUser(r *http.Request) *panelUser {
	user, _ := r.Context().Value(panelUserKey{}).(*panelUser)
	return user
}

func allowedDevice(kind device.Kind, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		target := device.Ref{ID: r.PathValue("id"), Kind: kind}
		if !device.ValidID(target.ID) || !currentUser(r).allows(target) {
			http.NotFound(w, r)
			return
		}
		handler(w, r)
	}
}

func (a *authenticator) protect(handler http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(a.users) == 0 {
			handler.ServeHTTP(w, r)
			return
		}
		user := a.sessionUser(r)
		if user == nil {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/login")
				http.Error(w, "Sign in required", http.StatusUnauthorized)
			} else {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
			}
			return
		}
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), panelUserKey{}, user)))
	}
}

func (a *authenticator) sessionUser(r *http.Request) *panelUser {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[cookie.Value]
	if !ok {
		return nil
	}
	if !time.Now().Before(session.expires) {
		delete(a.sessions, cookie.Value)
		return nil
	}
	return session.user
}

func (a *authenticator) loginPage(w http.ResponseWriter, r *http.Request) {
	if len(a.users) == 0 || a.sessionUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	render(w, "login", "")
}

func (a *authenticator) login(w http.ResponseWriter, r *http.Request) {
	if len(a.users) == 0 {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		loginError(w, http.StatusBadRequest, "Could not read the sign-in form.")
		return
	}
	user := a.users[r.PostForm.Get("username")]
	if user == nil || subtle.ConstantTimeCompare([]byte(r.PostForm.Get("password")), []byte(user.password)) != 1 {
		loginError(w, http.StatusUnauthorized, "Incorrect username or password.")
		return
	}
	token := rand.Text()
	now := time.Now()
	a.mu.Lock()
	for id, session := range a.sessions {
		if !now.Before(session.expires) {
			delete(a.sessions, id)
		}
	}
	if old, err := r.Cookie(sessionCookie); err == nil {
		delete(a.sessions, old.Value)
	}
	a.sessions[token] = panelSession{user: user, expires: now.Add(sessionLifetime)}
	a.mu.Unlock()
	setSessionCookie(w, r, token, int(sessionLifetime/time.Second))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *authenticator) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	setSessionCookie(w, r, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

func loginError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	render(w, "login", message)
}
