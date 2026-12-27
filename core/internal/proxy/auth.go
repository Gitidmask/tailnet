package proxy

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

type authSnapshot struct {
	enabled      bool
	usernameHash [sha256.Size]byte
	passwordHash [sha256.Size]byte
}

func authFromCredentials(credentials config.ProxyAuthCredentials) authSnapshot {
	if !credentials.Enabled {
		return authSnapshot{}
	}
	return authSnapshot{
		enabled:      true,
		usernameHash: sha256.Sum256([]byte(credentials.Username)),
		passwordHash: sha256.Sum256([]byte(credentials.Password)),
	}
}

func (a authSnapshot) matches(username, password string) bool {
	if !a.enabled {
		return false
	}
	usernameHash := sha256.Sum256([]byte(username))
	passwordHash := sha256.Sum256([]byte(password))
	usernameMatch := subtle.ConstantTimeCompare(usernameHash[:], a.usernameHash[:])
	passwordMatch := subtle.ConstantTimeCompare(passwordHash[:], a.passwordHash[:])
	return usernameMatch&passwordMatch == 1
}

func (s *Server) setAuth(credentials config.ProxyAuthCredentials, err error) {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if err != nil {
		s.auth = authSnapshot{}
		s.authErr = err.Error()
		return
	}
	s.auth = authFromCredentials(credentials)
	s.authErr = ""
}

func (s *Server) authState() (authSnapshot, string) {
	s.authMu.RLock()
	defer s.authMu.RUnlock()
	return s.auth, s.authErr
}

func (s *Server) currentAuth() authSnapshot {
	auth, _ := s.authState()
	return auth
}

func (s *Server) checkHTTPAuth(r *http.Request) bool {
	auth := s.currentAuth()
	if !auth.enabled {
		return true
	}
	values := r.Header.Values("Proxy-Authorization")
	if len(values) != 1 {
		return false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Basic") || token == "" {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return false
	}
	username, password, ok := strings.Cut(string(decoded), ":")
	if !ok {
		return false
	}
	return auth.matches(username, password)
}
