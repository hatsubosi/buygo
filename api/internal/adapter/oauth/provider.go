// Package oauth talks to the external login providers (Discord, LINE,
// Google) with the OAuth2 authorization-code flow, and signs the short-lived
// buygo_oauth cookie that carries the flow's state (A-13).
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Profile is what a provider tells us about the account that logged in.
type Profile struct {
	// Subject is the provider's stable id for the account.
	Subject string
	// DisplayName is the provider's display name, untrimmed; may be empty.
	DisplayName string
	// AccountName is the account's user name where the provider has one
	// separate from the display name (Discord); empty otherwise.
	AccountName string
	AvatarURL   string
	Email       string
}

// Provider is one login provider.
type Provider interface {
	// AuthURL is the provider's authorization page for this flow. An empty
	// codeChallenge sends no PKCE parameters.
	AuthURL(state, redirectURI, codeChallenge string) string
	// Exchange trades the authorization code for the account's profile.
	// Its errors never contain the code or any token.
	Exchange(ctx context.Context, code, redirectURI, codeVerifier string) (Profile, error)
}

// Endpoints are a provider's three URLs. Production uses the official
// constants; tests point them at an httptest server.
type Endpoints struct {
	Auth     string
	Token    string
	UserInfo string
}

// Config is one provider's client registration.
type Config struct {
	ClientID     string
	ClientSecret string
	Endpoints    Endpoints
	// HTTPClient defaults to a client with a 10-second timeout.
	HTTPClient *http.Client
}

func (c Config) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// NewVerifier returns a PKCE code verifier: 32 random bytes, base64url.
func NewVerifier() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Challenge returns the S256 code challenge for a verifier.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// authURL builds an authorization URL from the standard parameters plus extra.
func authURL(c Config, state, redirectURI, scope, codeChallenge string, extra url.Values) string {
	q := url.Values{
		"response_type": {"code"},
		"client_id":     {c.ClientID},
		"redirect_uri":  {redirectURI},
		"scope":         {scope},
		"state":         {state},
	}
	if codeChallenge != "" {
		q.Set("code_challenge", codeChallenge)
		q.Set("code_challenge_method", "S256")
	}
	for k, v := range extra {
		q[k] = v
	}
	sep := "?"
	if strings.Contains(c.Endpoints.Auth, "?") {
		sep = "&"
	}
	return c.Endpoints.Auth + sep + q.Encode()
}

// tokenResponse is the part of a token endpoint's answer we use.
type tokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
}

// exchangeCode posts the authorization code to the token endpoint, with the
// client secret in the form body.
func exchangeCode(ctx context.Context, c Config, code, redirectURI, codeVerifier string) (tokenResponse, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {c.ClientID},
		"client_secret": {c.ClientSecret},
	}
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}
	var tok tokenResponse
	if err := postForm(ctx, c, c.Endpoints.Token, form, &tok); err != nil {
		return tokenResponse{}, fmt.Errorf("token exchange: %w", err)
	}
	if tok.AccessToken == "" {
		return tokenResponse{}, errors.New("token exchange: no access_token in the response")
	}
	return tok, nil
}

func postForm(ctx context.Context, c Config, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	return doJSON(c, req, out)
}

func getJSON(ctx context.Context, c Config, endpoint, accessToken string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	return doJSON(c, req, out)
}

// doJSON sends req and decodes a 2xx JSON body into out. Errors carry the
// status but not the body, which may echo the code or a token.
func doJSON(c Config, req *http.Request, out any) error {
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return errors.New("request failed: " + redactURLError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("reading the response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%s answered %d", req.URL.Host, resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decoding the response from %s: %w", req.URL.Host, err)
	}
	return nil
}

// redactURLError keeps a transport error's cause without the request URL,
// whose query could carry secrets.
func redactURLError(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Op + ": " + ue.Err.Error()
	}
	return err.Error()
}
