package oauth_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/oauth"
	"github.com/hatsubosi/buygo/api/internal/testutil/fakeoauth"
)

const redirectURI = "http://buygo.test/auth/x/callback"

func TestProviders_AuthURL(t *testing.T) {
	scopes := map[fakeoauth.Kind]string{
		fakeoauth.Discord: "identify email",
		fakeoauth.Line:    "openid profile email",
		fakeoauth.Google:  "openid email profile",
	}
	for kind, scope := range scopes {
		f := fakeoauth.New(t, kind)
		raw := f.Provider().AuthURL("st", redirectURI, "chal")
		u, err := url.Parse(raw)
		require.NoError(t, err, kind)
		assert.True(t, strings.HasPrefix(raw, f.Endpoints().Auth+"?"), kind)
		q := u.Query()
		assert.Equal(t, "code", q.Get("response_type"), kind)
		assert.Equal(t, f.ClientID, q.Get("client_id"), kind)
		assert.Equal(t, redirectURI, q.Get("redirect_uri"), kind)
		assert.Equal(t, scope, q.Get("scope"), kind)
		assert.Equal(t, "st", q.Get("state"), kind)
		if kind == fakeoauth.Discord {
			assert.False(t, q.Has("code_challenge"), "Discord documents no PKCE for clients with a secret")
		} else {
			assert.Equal(t, "chal", q.Get("code_challenge"), kind)
			assert.Equal(t, "S256", q.Get("code_challenge_method"), kind)
		}
		assert.Empty(t, q.Get("client_secret"), "the secret never goes to the browser")

		noPKCE, err := url.Parse(f.Provider().AuthURL("st", redirectURI, ""))
		require.NoError(t, err)
		assert.Empty(t, noPKCE.Query().Get("code_challenge_method"), kind)
	}
}

func TestProviders_Exchange(t *testing.T) {
	ctx := context.Background()

	t.Run("discord", func(t *testing.T) {
		f := fakeoauth.New(t, fakeoauth.Discord)
		f.Grant("c1", fakeoauth.Account{Subject: "80351110224678912", DisplayName: "Nelly", AccountName: "nelly", Avatar: "8342729096ea3675442027381ff50dfe", Email: "nelly@example.test"})
		p, err := f.Provider().Exchange(ctx, "c1", redirectURI, "ver")
		require.NoError(t, err)
		assert.Equal(t, oauth.Profile{
			Subject: "80351110224678912", DisplayName: "Nelly", AccountName: "nelly",
			AvatarURL: "https://cdn.discordapp.com/avatars/80351110224678912/8342729096ea3675442027381ff50dfe.png",
			Email:     "nelly@example.test",
		}, p)
		form := f.LastTokenForm()
		assert.Equal(t, "c1", form.Get("code"))
		assert.False(t, form.Has("code_verifier"))
		assert.Equal(t, redirectURI, form.Get("redirect_uri"))

		f.Grant("c2", fakeoauth.Account{Subject: "2", AccountName: "plain"})
		p, err = f.Provider().Exchange(ctx, "c2", redirectURI, "")
		require.NoError(t, err)
		assert.Equal(t, oauth.Profile{Subject: "2", AccountName: "plain"}, p, "no global name, avatar or email")
		assert.False(t, f.LastTokenForm().Has("code_verifier"))
	})

	t.Run("line", func(t *testing.T) {
		f := fakeoauth.New(t, fakeoauth.Line)
		f.Grant("c1", fakeoauth.Account{Subject: "U4af4980629", DisplayName: "小明", Avatar: "https://profile.line-scdn.net/abc", Email: "m@example.test"})
		p, err := f.Provider().Exchange(ctx, "c1", redirectURI, "ver")
		require.NoError(t, err)
		assert.Equal(t, oauth.Profile{Subject: "U4af4980629", DisplayName: "小明", AvatarURL: "https://profile.line-scdn.net/abc", Email: "m@example.test"}, p)
		assert.Equal(t, "ver", f.LastTokenForm().Get("code_verifier"))
	})

	t.Run("google", func(t *testing.T) {
		f := fakeoauth.New(t, fakeoauth.Google)
		f.Grant("c1", fakeoauth.Account{Subject: "1097", DisplayName: "Ann", Avatar: "https://lh3.googleusercontent.com/a", Email: "ann@example.test"})
		p, err := f.Provider().Exchange(ctx, "c1", redirectURI, "ver")
		require.NoError(t, err)
		assert.Equal(t, oauth.Profile{Subject: "1097", DisplayName: "Ann", AvatarURL: "https://lh3.googleusercontent.com/a", Email: "ann@example.test"}, p)
		assert.Equal(t, "ver", f.LastTokenForm().Get("code_verifier"))
	})

	t.Run("failures never leak the code", func(t *testing.T) {
		for _, kind := range []fakeoauth.Kind{fakeoauth.Discord, fakeoauth.Line, fakeoauth.Google} {
			f := fakeoauth.New(t, kind)
			_, err := f.Provider().Exchange(ctx, "secret-code-unknown", redirectURI, "")
			require.Error(t, err, kind)
			assert.NotContains(t, err.Error(), "secret-code-unknown", kind)

			f.Grant("c1", fakeoauth.Account{Subject: "s"})
			f.FailToken = true
			_, err = f.Provider().Exchange(ctx, "c1", redirectURI, "")
			require.Error(t, err, kind)

			f.FailToken = false
			f.Grant("c2", fakeoauth.Account{})
			_, err = f.Provider().Exchange(ctx, "c2", redirectURI, "")
			assert.Error(t, err, "%s: a profile without an id is refused", kind)
		}
	})
}

func TestPKCE(t *testing.T) {
	// RFC 7636 appendix B.
	assert.Equal(t, "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", oauth.Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"))
	v1, err := oauth.NewVerifier()
	require.NoError(t, err)
	v2, err := oauth.NewVerifier()
	require.NoError(t, err)
	assert.Len(t, v1, 43)
	assert.NotEqual(t, v1, v2)
}

func TestFlowCookie(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	f := oauth.Flow{State: "st", Provider: "discord", Mode: oauth.ModeLink, UserID: "u", Redirect: "/me", Verifier: "v", CreatedAt: now.Unix()}
	sealed, err := oauth.SealFlow(key, f)
	require.NoError(t, err)

	got, err := oauth.OpenFlow(key, sealed, now.Add(oauth.FlowLifetime))
	require.NoError(t, err)
	assert.Equal(t, f, got)

	_, err = oauth.OpenFlow(key, sealed, now.Add(oauth.FlowLifetime+time.Second))
	assert.ErrorIs(t, err, oauth.ErrBadFlowCookie, "older than 10 minutes")
	_, err = oauth.OpenFlow([]byte(strings.Repeat("x", 32)), sealed, now)
	assert.ErrorIs(t, err, oauth.ErrBadFlowCookie, "another key")
	_, err = oauth.OpenFlow(key, "x"+sealed, now)
	assert.ErrorIs(t, err, oauth.ErrBadFlowCookie, "tampered payload")
	for _, bad := range []string{"", "nodot", "a.b", sealed + "x"} {
		_, err = oauth.OpenFlow(key, bad, now)
		assert.ErrorIs(t, err, oauth.ErrBadFlowCookie, bad)
	}

	c := oauth.FlowCookie("v", 600, true)
	assert.Equal(t, "/auth", c.Path)
	assert.True(t, c.HttpOnly)
	assert.True(t, c.Secure)
	assert.Equal(t, 600, c.MaxAge)
}

func TestParseCookieKey(t *testing.T) {
	k32 := strings.Repeat("A", 43) // 32 bytes, raw base64
	for _, v := range []string{k32, k32 + "=", strings.Repeat("_", 43)} {
		b, err := oauth.ParseCookieKey(v)
		require.NoError(t, err, v)
		assert.Len(t, b, 32)
	}
	for _, v := range []string{"", strings.Repeat("A", 40), "not base64!!"} {
		_, err := oauth.ParseCookieKey(v)
		assert.Error(t, err, v)
	}
}
