package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"clash2proxy/internal/service"
)

type loginAttempt struct {
	fails       int
	windowStart time.Time
	lockedUntil time.Time
}

type Server struct {
	app         *service.App
	jwtSecret   []byte
	webFS       fs.FS
	mux         *http.ServeMux
	setupMu     sync.Mutex
	corsOrigins map[string]bool
	corsAll     bool
	trustProxy  bool

	loginMu       sync.Mutex
	loginAttempts map[string]*loginAttempt

	coreUpdateMu    sync.Mutex
	coreUpdateCache *coreUpdateResult
	coreUpdateAt    time.Time
}

type adminClaims struct {
	UserID   int64  `json:"uid"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

type ctxKey string

const ctxAdminKey ctxKey = "admin"

func NewServer(app *service.App, jwtSecret []byte, webFS fs.FS) *Server {
	s := &Server{
		app:           app,
		jwtSecret:     jwtSecret,
		webFS:         webFS,
		mux:           http.NewServeMux(),
		corsOrigins:   make(map[string]bool),
		trustProxy:    strings.EqualFold(os.Getenv("CLASH2PROXY_TRUST_PROXY"), "true"),
		loginAttempts: make(map[string]*loginAttempt),
	}
	if raw := strings.TrimSpace(os.Getenv("CLASH2PROXY_CORS_ORIGINS")); raw != "" {
		for _, o := range strings.Split(raw, ",") {
			o = strings.TrimSpace(o)
			if o == "*" {
				s.corsAll = true
			} else if o != "" {
				s.corsOrigins[o] = true
			}
		}
	}
	s.registerRoutes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.corsMiddleware(s.mux)
}

func (s *Server) registerRoutes() {
	// Public endpoints
	s.mux.HandleFunc("GET /api/v1/setup/status", s.handleSetupStatus)
	s.mux.HandleFunc("POST /api/v1/setup", s.handleSetup)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)

	// Protected endpoints
	s.handleAuth("GET /api/v1/auth/me", s.handleMe)
	s.handleAuth("PUT /api/v1/auth/password", s.handleChangePassword)
	s.handleAuth("GET /api/v1/dashboard", s.handleDashboard)
	s.handleAuth("GET /api/v1/dashboard/realtime", s.handleDashboardRealtime)
	s.handleAuth("PUT /api/v1/dashboard/origin", s.handleSetDashboardOrigin)
	s.handleAuth("GET /api/v1/system/core-update", s.handleCheckCoreUpdate)

	s.handleAuth("GET /api/v1/subscriptions", s.handleListSubscriptions)
	s.handleAuth("POST /api/v1/subscriptions", s.handleCreateSubscription)
	s.handleAuth("PUT /api/v1/subscriptions/{id}", s.handleUpdateSubscription)
	s.handleAuth("DELETE /api/v1/subscriptions/{id}", s.handleDeleteSubscription)
	s.handleAuth("POST /api/v1/subscriptions/{id}/sync", s.handleSyncSubscription)

	s.handleAuth("GET /api/v1/nodes", s.handleListNodes)
	s.handleAuth("PUT /api/v1/nodes/{id}", s.handleUpdateNode)
	s.handleAuth("DELETE /api/v1/nodes/{id}", s.handleDeleteNode)
	s.handleAuth("POST /api/v1/nodes/{id}/probe", s.handleProbeNode)
	s.handleAuth("POST /api/v1/nodes/{id}/test", s.handleTestNodeURL)
	s.handleAuth("POST /api/v1/nodes/test-batch", s.handleBatchTestNodeURL)
	s.handleAuth("POST /api/v1/nodes/probe-all", s.handleProbeAllNodes)

	s.handleAuth("GET /api/v1/pools", s.handleListPools)
	s.handleAuth("POST /api/v1/pools", s.handleCreatePool)
	s.handleAuth("PUT /api/v1/pools/{id}", s.handleUpdatePool)
	s.handleAuth("DELETE /api/v1/pools/{id}", s.handleDeletePool)
	s.handleAuth("POST /api/v1/pools/{id}/probe", s.handleProbePool)

	s.handleAuth("GET /api/v1/accounts", s.handleListAccounts)
	s.handleAuth("POST /api/v1/accounts", s.handleCreateAccount)
	s.handleAuth("PUT /api/v1/accounts/{id}", s.handleUpdateAccount)
	s.handleAuth("DELETE /api/v1/accounts/{id}", s.handleDeleteAccount)

	s.handleAuth("GET /api/v1/listeners", s.handleListListeners)
	s.handleAuth("POST /api/v1/listeners", s.handleCreateListener)
	s.handleAuth("PUT /api/v1/listeners/{id}", s.handleUpdateListener)
	s.handleAuth("DELETE /api/v1/listeners/{id}", s.handleDeleteListener)

	s.handleAuth("GET /api/v1/blacklist", s.handleListBlacklist)
	s.handleAuth("POST /api/v1/blacklist", s.handleCreateBlacklist)
	s.handleAuth("POST /api/v1/blacklist/batch", s.handleBatchCreateBlacklist)
	s.handleAuth("PUT /api/v1/blacklist/{id}", s.handleUpdateBlacklist)
	s.handleAuth("DELETE /api/v1/blacklist/{id}", s.handleDeleteBlacklist)

	s.handleAuth("GET /api/v1/logs", s.handleListLogs)
	s.handleAuth("GET /api/v1/settings", s.handleGetSettings)
	s.handleAuth("PUT /api/v1/settings", s.handleSaveSettings)

	// Embedded SPA fallback
	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) handleAuth(pattern string, fn http.HandlerFunc) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		tokenStr := strings.TrimPrefix(authz, "Bearer ")
		if tokenStr == "" || tokenStr == authz {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing bearer token"})
			return
		}
		claims := &adminClaims{}
		tok, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, errors.New("unexpected signing method")
			}
			return s.jwtSecret, nil
		})
		if err != nil || !tok.Valid {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid or expired token"})
			return
		}
		// Immediately invalidate tokens issued before the latest password change
		u, err := s.app.Repo.GetAdminUserByUsername(r.Context(), claims.Username)
		if err != nil || u == nil || claims.IssuedAt == nil || claims.IssuedAt.Time.Unix() < u.UpdatedAt.Unix() {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "token revoked, please sign in again"})
			return
		}
		ctx := context.WithValue(r.Context(), ctxAdminKey, claims)
		fn(w, r.WithContext(ctx))
	})
}

func (s *Server) signToken(uid int64, username string) (string, error) {
	claims := adminClaims{
		UserID:   uid,
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(7 * 24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.jwtSecret)
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if s.corsAll {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else if s.corsOrigins[origin] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) clientIP(r *http.Request) string {
	if s.trustProxy {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			if first, _, ok := strings.Cut(xff, ","); ok {
				return strings.TrimSpace(first)
			}
			return xff
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

func (s *Server) isLoginBlocked(ip string) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	a, ok := s.loginAttempts[ip]
	if !ok {
		return false
	}
	if !a.lockedUntil.IsZero() && time.Now().Before(a.lockedUntil) {
		return true
	}
	return false
}

func (s *Server) recordLoginFailure(ip string) {
	now := time.Now()
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	a, ok := s.loginAttempts[ip]
	if !ok || now.Sub(a.windowStart) > 5*time.Minute {
		a = &loginAttempt{windowStart: now}
		s.loginAttempts[ip] = a
	}
	a.fails++
	if a.fails >= 10 {
		a.lockedUntil = now.Add(5 * time.Minute)
	}
}

func (s *Server) clearLoginFailures(ip string) {
	s.loginMu.Lock()
	delete(s.loginAttempts, ip)
	s.loginMu.Unlock()
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "endpoint not found"})
		return
	}
	if s.webFS == nil {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("Web UI not embedded"))
		return
	}
	clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	if f, err := s.webFS.Open(clean); err == nil {
		stat, _ := f.Stat()
		_ = f.Close()
		if stat != nil && !stat.IsDir() {
			http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
			return
		}
	}
	// Fallback to index.html for React Router SPA routes
	data, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(dst)
}

func parsePathID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}
