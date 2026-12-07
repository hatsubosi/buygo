// Package fakeoauth is an httptest stand-in for the Discord, LINE and Google
// OAuth servers, so login tests never call the real services.
package fakeoauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/hatsubosi/buygo/api/internal/adapter/oauth"
)

// Kind selects which provider's wire format the server speaks.
type Kind string

const (
	Discord Kind = "discord"
	Line    Kind = "line"
	Google  Kind = "google"
)

// Account is one account at the fake provider. For Discord, Avatar is the
// avatar hash; for LINE and Google it is the picture URL.
type Account struct {
	Subject     string
	DisplayName string
	AccountName string
	Avatar      string
	Email       string
}

// Server is a fake provider. Register codes with Grant; the code's account
// comes back from the user-info endpoint.
type Server struct {
	Kind         Kind
	ClientID     string
	ClientSecret string
	srv          *httptest.Server

	mu sync.Mutex
	// codes maps an authorization code to its account.
	codes map[string]Account
	// TokenForms records every form posted to the token endpoint.
	TokenForms []url.Values
	// FailToken makes the token endpoint answer 500.
	FailToken bool
}

// New starts a fake provider; it stops when the test ends.
func New(t testing.TB, kind Kind) *Server {
	t.Helper()
	s := &Server{Kind: kind, ClientID: string(kind) + "-client", ClientSecret: string(kind) + "-test-secret", codes: map[string]Account{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", s.token)
	mux.HandleFunc("GET /userinfo", s.userinfo)
	mux.HandleFunc("POST /verify", s.verify)
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

// Endpoints are the fake's URLs in the shape the real provider uses.
func (s *Server) Endpoints() oauth.Endpoints {
	ui := s.srv.URL + "/userinfo"
	if s.Kind == Line {
		ui = s.srv.URL + "/verify"
	}
	return oauth.Endpoints{Auth: s.srv.URL + "/authorize", Token: s.srv.URL + "/token", UserInfo: ui}
}

// Config is an oauth.Config for this fake.
func (s *Server) Config() oauth.Config {
	return oauth.Config{ClientID: s.ClientID, ClientSecret: s.ClientSecret, Endpoints: s.Endpoints()}
}

// Provider returns the real implementation for this kind, pointed at the fake.
func (s *Server) Provider() oauth.Provider {
	switch s.Kind {
	case Discord:
		return oauth.NewDiscord(s.Config())
	case Line:
		return oauth.NewLine(s.Config())
	default:
		return oauth.NewGoogle(s.Config())
	}
}

// Grant makes code log in as a.
func (s *Server) Grant(code string, a Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.codes[code] = a
}

// LastTokenForm returns the most recent token request, or nil.
func (s *Server) LastTokenForm() url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.TokenForms) == 0 {
		return nil
	}
	return s.TokenForms[len(s.TokenForms)-1]
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.TokenForms = append(s.TokenForms, r.PostForm)
	_, ok := s.codes[r.PostForm.Get("code")]
	fail := s.FailToken
	s.mu.Unlock()
	if fail {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	if !ok || r.PostForm.Get("client_id") != s.ClientID || r.PostForm.Get("client_secret") != s.ClientSecret ||
		r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("redirect_uri") == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	code := r.PostForm.Get("code")
	writeJSON(w, map[string]string{"access_token": "at-" + code, "id_token": "it-" + code, "token_type": "Bearer"})
}

func (s *Server) account(prefix, token string) (Account, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.codes[strings.TrimPrefix(token, prefix)]
	return a, ok && strings.HasPrefix(token, prefix)
}

func (s *Server) userinfo(w http.ResponseWriter, r *http.Request) {
	a, ok := s.account("at-", strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch s.Kind {
	case Discord:
		body := map[string]any{"id": a.Subject, "username": a.AccountName, "global_name": nil, "avatar": nil, "verified": true}
		if a.DisplayName != "" {
			body["global_name"] = a.DisplayName
		}
		if a.Avatar != "" {
			body["avatar"] = a.Avatar
		}
		if a.Email != "" {
			body["email"] = a.Email
		}
		writeJSON(w, body)
	default:
		writeJSON(w, map[string]any{"sub": a.Subject, "name": a.DisplayName, "picture": a.Avatar, "email": a.Email, "email_verified": a.Email != ""})
	}
}

func (s *Server) verify(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.PostForm.Get("client_id") != s.ClientID {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	a, ok := s.account("it-", r.PostForm.Get("id_token"))
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	body := map[string]any{"iss": "https://access.line.me", "sub": a.Subject, "aud": s.ClientID, "name": a.DisplayName, "picture": a.Avatar}
	if a.Email != "" {
		body["email"] = a.Email
	}
	writeJSON(w, body)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
