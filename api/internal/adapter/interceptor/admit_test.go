package interceptor_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// AdmitUser applies the interceptor's rules before the body is read.
func TestAdmit(t *testing.T) {
	e := newEnv(t)
	ai := interceptor.NewAuthInterceptor(e.svc, interceptor.Config{SiteOrigin: siteOrigin, SecureCookie: true})
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	p := e.newSession(t, u)
	tok := e.newToken(t, u, t0.Add(30*day))
	gone := fixtures.User(t, e.db, "gone", user.RoleOrganizer)
	suspended := e.newSession(t, gone)
	require.NoError(t, e.users.Suspend(context.Background(), gone.ID, e.clk.Now()))

	var seen auth.Identity
	admit := func(c creds, refuse error) (bool, *httptest.ResponseRecorder) {
		seen = auth.Identity{}
		r := httptest.NewRequest(http.MethodPost, "/buygo.v1.UploadService/UploadImage", nil)
		r.Header.Set("Content-Type", "application/json")
		c.apply(r.Header)
		w := httptest.NewRecorder()
		_, ok := ai.AdmitUser(w, r, func(ctx context.Context) error {
			seen, _ = auth.FromContext(ctx)
			return refuse
		})
		return ok, w
	}
	code := func(w *httptest.ResponseRecorder) string {
		var body struct{ Code string }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), w.Body.String())
		return body.Code
	}

	for name, c := range map[string]creds{"session": session(p), "token": token(tok)} {
		ok, w := admit(c, nil)
		assert.True(t, ok, name)
		assert.Empty(t, w.Body.String(), name)
		assert.Equal(t, auth.Identity{UserID: u.ID, Role: user.RoleOrganizer, ViaToken: name == "token"}, seen, name)
	}
	for name, tt := range map[string]struct {
		c      creds
		refuse error
		want   string
	}{
		"nobody":         {creds{}, nil, "unauthenticated"},
		"a bad token":    {token("nope"), nil, "unauthenticated"},
		"a suspended":    {session(suspended), nil, "permission_denied"},
		"another origin": {creds{cookie: p, origin: "https://evil.example"}, nil, "permission_denied"},
		"not allowed":    {session(p), connect.NewError(connect.CodePermissionDenied, errors.New("no")), "permission_denied"},
	} {
		ok, w := admit(tt.c, tt.refuse)
		assert.False(t, ok, name)
		assert.Equal(t, tt.want, code(w), name)
		assert.Equal(t, tt.refuse != nil, seen.UserID != "", "%s: the caller is asked about only when known", name)
	}

	// The renewed session reaches the browser although the interceptor, which
	// runs next, sees nothing left to renew.
	e.clk.Advance(25 * time.Hour)
	ok, w := admit(session(p), nil)
	assert.True(t, ok)
	cookie := sessionCookie(t, w.Result().Header)
	require.NotNil(t, cookie)
	assert.Equal(t, p, cookie.Value)
	assert.Positive(t, cookie.MaxAge)
}

// unreadBody fails the test when anything reads the request body.
type unreadBody struct{ t *testing.T }

func (b unreadBody) Read([]byte) (int, error) {
	b.t.Error("the body was read")
	return 0, errors.New("the body must stay unread")
}

// UP-02: who the caller is and whether they may upload is answered from the
// headers; the picture in the body is not read for it, whatever the answer.
func TestRule_UP02_AdmitAnswersWithoutReadingTheBody(t *testing.T) {
	e := newEnv(t)
	ai := interceptor.NewAuthInterceptor(e.svc, interceptor.Config{SiteOrigin: siteOrigin, SecureCookie: true})
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	p := e.newSession(t, u)
	gone := fixtures.User(t, e.db, "gone", user.RoleOrganizer)
	suspended := e.newSession(t, gone)
	require.NoError(t, e.users.Suspend(context.Background(), gone.ID, e.clk.Now()))

	for name, tt := range map[string]struct {
		c      creds
		refuse error
		want   int
	}{
		"nobody":      {creds{}, nil, http.StatusUnauthorized},
		"a suspended": {session(suspended), nil, http.StatusForbidden},
		"not allowed": {session(p), connect.NewError(connect.CodePermissionDenied, errors.New("no")), http.StatusForbidden},
		"used up":     {session(p), connect.NewError(connect.CodeResourceExhausted, errors.New("no")), http.StatusTooManyRequests},
		"admitted":    {session(p), nil, http.StatusOK},
	} {
		r := httptest.NewRequest(http.MethodPost, "/buygo.v1.UploadService/UploadImage", unreadBody{t})
		r.Header.Set("Content-Type", "application/json")
		tt.c.apply(r.Header)
		w := httptest.NewRecorder()
		_, ok := ai.AdmitUser(w, r, func(context.Context) error { return tt.refuse })
		assert.Equal(t, tt.want == http.StatusOK, ok, name)
		assert.Equal(t, tt.want, w.Code, name)
	}
}

// UP-04: the gate learns who is calling from the same check that admits them,
// and only when the answer is yes.
func TestRule_UP04_AdmitUserTellsWhoIsCalling(t *testing.T) {
	e := newEnv(t)
	ai := interceptor.NewAuthInterceptor(e.svc, interceptor.Config{SiteOrigin: siteOrigin, SecureCookie: true})
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	p := e.newSession(t, u)

	for name, tt := range map[string]struct {
		c      creds
		refuse error
		want   string
	}{
		"admitted":    {session(p), nil, u.ID},
		"nobody":      {creds{}, nil, ""},
		"not allowed": {session(p), connect.NewError(connect.CodePermissionDenied, errors.New("no")), ""},
	} {
		r := httptest.NewRequest(http.MethodPost, "/buygo.v1.UploadService/UploadImage", nil)
		r.Header.Set("Content-Type", "application/json")
		tt.c.apply(r.Header)
		w := httptest.NewRecorder()
		id, ok := ai.AdmitUser(w, r, func(context.Context) error { return tt.refuse })
		assert.Equal(t, tt.want != "", ok, name)
		assert.Equal(t, tt.want, id, name)
	}
}
