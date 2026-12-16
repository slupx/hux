package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	sessionCookieName = "hux_session"
	csrfCookieName    = "hux_csrf"
	csrfHeaderName    = "X-CSRF-Token"

	sessionTTL           = 24 * time.Hour
	maxLoginBodyBytes    = 4 << 10 // 4 KiB
	loginRateLimitMax    = 10
	loginRateLimitWindow = time.Minute
)

type session struct {
	username  string
	expiresAt time.Time
}

type rateWindow struct {
	count   int
	resetAt time.Time
}

// Service handles single-admin authentication, session management, CSRF validation,
// and login rate limiting.
type Service struct {
	userDigest [32]byte
	passDigest [32]byte
	username   string
	secure     bool

	mu       sync.RWMutex
	sessions map[string]session

	rateMu      sync.Mutex
	loginLimits map[string]rateWindow
}

// NewService creates an auth Service. Returns an error if adminPassword is empty.
// TODO(security): When deploying behind HTTPS, ensure secureCookies is true and
// consider upgrading the session cookie name to use the __Host- prefix.
func NewService(adminUser, adminPassword string, secureCookies bool) (*Service, error) {
	if adminUser == "" {
		return nil, errors.New("HUX_ADMIN_USER must not be empty")
	}
	if adminPassword == "" {
		return nil, errors.New("HUX_ADMIN_PASSWORD must be set")
	}

	return &Service{
		userDigest:  sha256.Sum256([]byte(adminUser)),
		passDigest:  sha256.Sum256([]byte(adminPassword)),
		username:    adminUser,
		secure:      secureCookies,
		sessions:    make(map[string]session),
		loginLimits: make(map[string]rateWindow),
	}, nil
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Service) Login(w http.ResponseWriter, r *http.Request) {
	if !s.allowLoginAttempt(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts, please try again later")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
	var req loginRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request body")
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "request body must contain a single JSON object")
		return
	}

	if !s.verifyCredentials(req.Username, req.Password) {
		slog.Warn("failed admin login attempt", "remote_ip", clientIP(r))
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	sessionID, err := randomToken(32)
	if err != nil {
		slog.Error("failed to generate session token", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	csrfToken, err := randomToken(32)
	if err != nil {
		slog.Error("failed to generate csrf token", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	expiresAt := time.Now().UTC().Add(sessionTTL)
	s.mu.Lock()
	s.pruneExpiredLocked(time.Now().UTC())
	s.sessions[sessionID] = session{
		username:  s.username,
		expiresAt: expiresAt,
	}
	s.mu.Unlock()

	s.setCookie(w, sessionCookieName, sessionID, true, int(sessionTTL.Seconds()))
	s.setCookie(w, csrfCookieName, csrfToken, false, int(sessionTTL.Seconds()))

	slog.Info("admin logged in", "username", s.username)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      s.username,
	})
}

func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		s.mu.Lock()
		delete(s.sessions, cookie.Value)
		s.mu.Unlock()
	}

	s.setCookie(w, sessionCookieName, "", true, -1)
	s.setCookie(w, csrfCookieName, "", false, -1)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) Me(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.validSession(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	// Ensure a CSRF cookie is present for authenticated browsers.
	if _, err := r.Cookie(csrfCookieName); err != nil {
		if csrfToken, genErr := randomToken(32); genErr == nil {
			s.setCookie(w, csrfCookieName, csrfToken, false, int(sessionTTL.Seconds()))
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      sess.username,
	})
}

// RequireAuth enforces either valid HTTP Basic Auth (for CLI clients) or a valid
// server-side session cookie with double-submit CSRF validation on state-changing methods.
func (s *Service) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, hasBasic := r.BasicAuth(); hasBasic {
			if !s.verifyCredentials(user, pass) {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
			return
		}

		if _, ok := s.validSession(r); !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		if isStateChanging(r.Method) {
			csrfCookie, err := r.Cookie(csrfCookieName)
			csrfHeader := r.Header.Get(csrfHeaderName)
			if err != nil || csrfCookie.Value == "" || csrfHeader == "" ||
				subtle.ConstantTimeCompare([]byte(csrfCookie.Value), []byte(csrfHeader)) != 1 {
				writeError(w, http.StatusForbidden, "invalid csrf token")
				return
			}
		}

		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Service) verifyCredentials(username, password string) bool {
	userHash := sha256.Sum256([]byte(username))
	passHash := sha256.Sum256([]byte(password))
	userOK := subtle.ConstantTimeCompare(userHash[:], s.userDigest[:]) == 1
	passOK := subtle.ConstantTimeCompare(passHash[:], s.passDigest[:]) == 1
	return userOK && passOK
}

func (s *Service) validSession(r *http.Request) (session, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return session{}, false
	}

	now := time.Now().UTC()
	s.mu.RLock()
	sess, ok := s.sessions[cookie.Value]
	s.mu.RUnlock()
	if !ok {
		return session{}, false
	}

	if now.After(sess.expiresAt) {
		s.mu.Lock()
		delete(s.sessions, cookie.Value)
		s.mu.Unlock()
		return session{}, false
	}

	return sess, true
}

func (s *Service) pruneExpiredLocked(now time.Time) {
	for id, sess := range s.sessions {
		if now.After(sess.expiresAt) {
			delete(s.sessions, id)
		}
	}
}

func (s *Service) allowLoginAttempt(ip string) bool {
	now := time.Now()
	s.rateMu.Lock()
	defer s.rateMu.Unlock()

	win, ok := s.loginLimits[ip]
	if !ok || now.After(win.resetAt) {
		s.loginLimits[ip] = rateWindow{count: 1, resetAt: now.Add(loginRateLimitWindow)}
		return true
	}
	if win.count >= loginRateLimitMax {
		return false
	}
	win.count++
	s.loginLimits[ip] = win
	return true
}

func (s *Service) setCookie(w http.ResponseWriter, name, value string, httpOnly bool, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: httpOnly,
		Secure:   s.secure,
		SameSite: http.SameSiteStrictMode,
	})
}

func isStateChanging(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func randomToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
