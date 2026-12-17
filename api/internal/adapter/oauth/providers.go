package oauth

import (
	"context"
	"errors"
	"net/url"
)

// Official endpoints. They are constants, not settings: tests replace the
// Endpoints field instead (stage-1.md 1-5).
var (
	DiscordEndpoints = Endpoints{ // #nosec G101 -- public addresses, not credentials.
		Auth:     "https://discord.com/oauth2/authorize",
		Token:    "https://discord.com/api/oauth2/token",
		UserInfo: "https://discord.com/api/users/@me",
	}
	LineEndpoints = Endpoints{ // #nosec G101 -- public addresses, not credentials.
		Auth:     "https://access.line.me/oauth2/v2.1/authorize",
		Token:    "https://api.line.me/oauth2/v2.1/token",
		UserInfo: "https://api.line.me/oauth2/v2.1/verify",
	}
	GoogleEndpoints = Endpoints{ // #nosec G101 -- public addresses, not credentials.
		Auth:     "https://accounts.google.com/o/oauth2/v2/auth",
		Token:    "https://oauth2.googleapis.com/token",
		UserInfo: "https://openidconnect.googleapis.com/v1/userinfo",
	}
)

// discordCDN serves Discord avatars.
const discordCDN = "https://cdn.discordapp.com"

var errNoSubject = errors.New("the provider's profile has no account id")

// Discord logs in with Discord: scopes identify and email, profile from
// GET /users/@me. It sends no PKCE parameters: Discord documents PKCE only
// for public clients (auth method "none"), not for a client with a secret,
// so the flow relies on the state and the client secret.
type Discord struct{ cfg Config }

func NewDiscord(cfg Config) *Discord { return &Discord{cfg: cfg} }

func (p *Discord) AuthURL(state, redirectURI, codeChallenge string) string {
	return authURL(p.cfg, state, redirectURI, "identify email", "", nil)
}

func (p *Discord) Exchange(ctx context.Context, code, redirectURI, _ string) (Profile, error) {
	tok, err := exchangeCode(ctx, p.cfg, code, redirectURI, "")
	if err != nil {
		return Profile{}, err
	}
	var u struct {
		ID         string  `json:"id"`
		Username   string  `json:"username"`
		GlobalName *string `json:"global_name"`
		Avatar     *string `json:"avatar"`
		Email      *string `json:"email"`
		Verified   bool    `json:"verified"`
	}
	if err := getJSON(ctx, p.cfg, p.cfg.Endpoints.UserInfo, tok.AccessToken, &u); err != nil {
		return Profile{}, err
	}
	if u.ID == "" {
		return Profile{}, errNoSubject
	}
	prof := Profile{Subject: u.ID, AccountName: u.Username}
	if u.GlobalName != nil {
		prof.DisplayName = *u.GlobalName
	}
	if u.Avatar != nil && *u.Avatar != "" {
		prof.AvatarURL = discordCDN + "/avatars/" + url.PathEscape(u.ID) + "/" + url.PathEscape(*u.Avatar) + ".png"
	}
	if u.Email != nil && u.Verified {
		prof.Email = *u.Email
	}
	return prof, nil
}

// Line logs in with LINE: OpenID Connect, profile from the ID token, checked
// by LINE's verify endpoint (no local signature handling).
type Line struct{ cfg Config }

func NewLine(cfg Config) *Line { return &Line{cfg: cfg} }

func (p *Line) AuthURL(state, redirectURI, codeChallenge string) string {
	return authURL(p.cfg, state, redirectURI, "openid profile email", codeChallenge, nil)
}

func (p *Line) Exchange(ctx context.Context, code, redirectURI, codeVerifier string) (Profile, error) {
	tok, err := exchangeCode(ctx, p.cfg, code, redirectURI, codeVerifier)
	if err != nil {
		return Profile{}, err
	}
	if tok.IDToken == "" {
		return Profile{}, errors.New("token exchange: no id_token in the response")
	}
	var claims struct {
		Sub     string `json:"sub"`
		Name    string `json:"name"`
		Picture string `json:"picture"`
		Email   string `json:"email"`
	}
	form := url.Values{"id_token": {tok.IDToken}, "client_id": {p.cfg.ClientID}}
	if err := postForm(ctx, p.cfg, p.cfg.Endpoints.UserInfo, form, &claims); err != nil {
		return Profile{}, err
	}
	if claims.Sub == "" {
		return Profile{}, errNoSubject
	}
	return Profile{Subject: claims.Sub, DisplayName: claims.Name, AvatarURL: claims.Picture, Email: claims.Email}, nil
}

// Google logs in with Google: OpenID Connect, profile from the userinfo
// endpoint.
type Google struct{ cfg Config }

func NewGoogle(cfg Config) *Google { return &Google{cfg: cfg} }

func (p *Google) AuthURL(state, redirectURI, codeChallenge string) string {
	return authURL(p.cfg, state, redirectURI, "openid email profile", codeChallenge, nil)
}

func (p *Google) Exchange(ctx context.Context, code, redirectURI, codeVerifier string) (Profile, error) {
	tok, err := exchangeCode(ctx, p.cfg, code, redirectURI, codeVerifier)
	if err != nil {
		return Profile{}, err
	}
	var u struct {
		Sub           string `json:"sub"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err := getJSON(ctx, p.cfg, p.cfg.Endpoints.UserInfo, tok.AccessToken, &u); err != nil {
		return Profile{}, err
	}
	if u.Sub == "" {
		return Profile{}, errNoSubject
	}
	prof := Profile{Subject: u.Sub, DisplayName: u.Name, AvatarURL: u.Picture}
	if u.EmailVerified {
		prof.Email = u.Email
	}
	return prof, nil
}
