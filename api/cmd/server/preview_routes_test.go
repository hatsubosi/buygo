package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/adapter/handler"
	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

type previewSite struct {
	t      *testing.T
	db     *gorm.DB
	server http.Handler
	owner  *user.User
}

// newPreviewSite is the route as main registers it, behind the security
// headers.
func newPreviewSite(t *testing.T) *previewSite {
	t.Helper()
	database := pgtest.New(t)
	mux := http.NewServeMux()
	registerPreviewRoutes(mux, database, &settings.Settings{SiteOrigin: "https://buygo.test", DefaultTimeZone: "Asia/Taipei"})
	return &previewSite{t: t, db: database, server: securityHeaders(mux), owner: fixtures.User(t, database, "shop", user.RoleOrganizer)}
}

// insert adds a group buy ("g") or an event ("e") and gives its ID.
func (s *previewSite) insert(kind, title, status, visibility string) string {
	s.t.Helper()
	id := uuid.NewString()
	var archived any
	if status == "archived" {
		archived = time.Now()
	}
	query := `INSERT INTO group_buys (id, creator_id, title, status, visibility, archived_at, source_currency, exchange_rate)
		VALUES (?, ?, ?, ?, ?, ?, 'JPY', 1)`
	if kind == "e" {
		query = `INSERT INTO events (id, creator_id, title, status, visibility, archived_at, start_time, end_time)
			VALUES (?, ?, ?, ?, ?, ?, now(), now())`
	}
	require.NoError(s.t, s.db.Exec(query, id, s.owner.ID, title, status, visibility, archived).Error)
	return id
}

type previewAnswer struct {
	Status int
	Header http.Header
	Body   string
}

func ask(server http.Handler, path string, cookies ...*http.Cookie) previewAnswer {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	return previewAnswer{rec.Code, rec.Result().Header, rec.Body.String()}
}

// failing answers every question with an error, once its context is over when
// slow is set.
type failing struct {
	slow bool
	left *time.Duration // until the context's deadline
}

func (f failing) read(ctx context.Context) (*service.Preview, error) {
	if !f.slow {
		return nil, errors.New("the database is gone")
	}
	deadline, ok := ctx.Deadline()
	if ok {
		*f.left = time.Until(deadline)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f failing) GroupBuy(ctx context.Context, _ string) (*service.Preview, error) {
	return f.read(ctx)
}
func (f failing) Event(ctx context.Context, _ string) (*service.Preview, error) { return f.read(ctx) }

func TestRule_PV02_HiddenAnswersAreIdentical(t *testing.T) {
	s := newPreviewSite(t)
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)

	var left time.Duration
	broken := func(slow bool) http.Handler {
		mux := http.NewServeMux()
		handler.NewPreviewHTTPHandler(failing{slow, &left}).Register(mux)
		return securityHeaders(mux)
	}
	var want *previewAnswer
	for _, kind := range []string{"g", "e"} {
		deleted := s.insert(kind, "Secret", "open", "everyone")
		table := map[string]string{"g": "group_buys", "e": "events"}[kind]
		require.NoError(t, s.db.Exec("DELETE FROM "+table+" WHERE id = ?", deleted).Error)
		path := func(id string) string { return "/preview/" + kind + "/" + id }
		open := s.insert(kind, "Shown", "open", "everyone")
		require.NotEmpty(t, ask(s.server, path(open)).Header.Get(handler.PreviewHeader), "the route does answer")
		other := map[string]string{"g": "e", "e": "g"}[kind]

		got := map[string]previewAnswer{
			"draft":             ask(s.server, path(s.insert(kind, "Secret", "draft", "everyone"))),
			"archived":          ask(s.server, path(s.insert(kind, "Secret", "archived", "everyone"))),
			"deleted":           ask(s.server, path(deleted)),
			"unknown id":        ask(s.server, path(uuid.NewString())),
			"signed-in only":    ask(s.server, path(s.insert(kind, "Secret", "open", "signed_in"))),
			"signed-in draft":   ask(s.server, path(s.insert(kind, "Secret", "draft", "signed_in"))),
			"not a uuid":        ask(s.server, path("not-a-uuid")),
			"braced uuid":       ask(s.server, path("%7B"+open+"%7D")),
			"the other kind":    ask(s.server, "/preview/"+other+"/"+open),
			"an unknown kind":   ask(s.server, "/preview/x/"+open),
			"an internal error": ask(broken(false), path(open)),
			// Refused before anything is asked, so nothing is logged.
			"not a uuid, broken": ask(broken(false), path("never-asked")),
			"too slow":           ask(broken(true), path(open)),
			// The product of a link changes nothing of the above (PV-11).
			"draft, with a product":    ask(s.server, path(s.insert(kind, "Secret", "draft", "everyone"))+"?p="+uuid.NewString()),
			"deleted, with a product":  ask(s.server, path(deleted)+"?p="+uuid.NewString()),
			"unknown, with no product": ask(s.server, path(uuid.NewString())+"?p="),
			"error, with a product":    ask(broken(false), path(open)+"?p="+uuid.NewString()),
		}
		for name, a := range got {
			a.Header.Del("Date")
			if want == nil {
				w := a
				want = &w
				assert.Equal(t, http.StatusNoContent, w.Status)
				assert.Empty(t, w.Body)
				assert.Empty(t, w.Header.Get(handler.PreviewHeader))
			}
			assert.Equal(t, *want, a, "%s: %s", kind, name)
		}
	}
	assert.Positive(t, left)
	assert.LessOrEqual(t, left, 1500*time.Millisecond)
	assert.Contains(t, log.String(), "the database is gone")
	assert.Contains(t, log.String(), "/preview/g/")
	assert.NotContains(t, log.String(), "Secret")
	assert.NotContains(t, log.String(), "never-asked")
}

func TestRule_PV03_SessionIsIgnored(t *testing.T) {
	s := newPreviewSite(t)
	admin := fixtures.User(t, s.db, "admin", user.RoleSysAdmin)
	sessions := service.NewSessionService(postgres.NewUserRepository(s.db), postgres.NewSessionRepository(s.db),
		postgres.NewAccessTokenRepository(s.db), time.Now)
	cookie := func(u *user.User) *http.Cookie {
		value, err := sessions.CreateSession(context.Background(), u.ID)
		require.NoError(t, err)
		_, err = sessions.AuthenticateSession(context.Background(), value)
		require.NoError(t, err, "the cookie does sign in")
		return &http.Cookie{Name: interceptor.SessionCookieName, Value: value}
	}
	cookies := []*http.Cookie{cookie(s.owner), cookie(admin)}
	for _, kind := range []string{"g", "e"} {
		for name, id := range map[string]string{
			"draft":          s.insert(kind, "T", "draft", "everyone"),
			"signed-in only": s.insert(kind, "T", "open", "signed_in"),
			"open":           s.insert(kind, "T", "open", "everyone"),
		} {
			guest := ask(s.server, "/preview/"+kind+"/"+id)
			assert.Equal(t, name == "open", guest.Header.Get(handler.PreviewHeader) != "", "%s %s", kind, name)
			for _, c := range cookies {
				signedIn := ask(s.server, "/preview/"+kind+"/"+id, c)
				assert.Equal(t, guest.Header.Get(handler.PreviewHeader), signedIn.Header.Get(handler.PreviewHeader), "%s %s", kind, name)
				assert.Equal(t, guest.Status, signedIn.Status)
				assert.Empty(t, signedIn.Body)
			}
		}
	}
}

// tags decodes the header and reads it back as a browser would: meta elements
// only, property to content.
func tags(t *testing.T, a previewAnswer) map[string]string {
	t.Helper()
	fragment, err := base64.StdEncoding.DecodeString(a.Header.Get(handler.PreviewHeader))
	require.NoError(t, err)
	nodes, err := html.ParseFragment(bytes.NewReader(fragment), &html.Node{Type: html.ElementNode, Data: "head", DataAtom: atom.Head})
	require.NoError(t, err)
	out := map[string]string{}
	for _, n := range nodes {
		require.Equal(t, html.ElementNode, n.Type, string(fragment))
		require.Equal(t, atom.Meta, n.DataAtom, string(fragment))
		require.Nil(t, n.FirstChild)
		require.Len(t, n.Attr, 2, string(fragment))
		require.Equal(t, "property", n.Attr[0].Key)
		require.Equal(t, "content", n.Attr[1].Key)
		out[n.Attr[0].Val] = n.Attr[1].Val
	}
	return out
}

func TestRule_PV05_NamesAreEscaped(t *testing.T) {
	s := newPreviewSite(t)
	for given, cleaned := range map[string]string{
		`\"><script>alert(1)</script>`: `\"><script>alert(1)</script>`,
		`it's "it"`:                    `it's "it"`,
		`&amp; & &lt;`:                 `&amp; & &lt;`,
		"two\r\nlines\tand\u0007 more": "two lines and more",
		"abc\u202edef":                 "abcdef",
		"party 🎉👨‍👩‍👧":                 "party 🎉👨‍👩‍👧",
		`{{env "X"}}`:                  `{{env "X"}}`,
		`<!--% env "X" %-->`:           `<!--% env "X" %-->`,
		`{env.X}`:                      `{env.X}`,
		strings.Repeat(`"`, 100):       strings.Repeat(`"`, 100),
		strings.Repeat("團", 100):       strings.Repeat("團", 100),
	} {
		gb := s.insert("g", given, "open", "everyone")
		ev := s.insert("e", given, "open", "everyone")
		// The display name and the location are the other texts people write;
		// a name holds 50 characters.
		named := len([]rune(given)) <= 50
		if named {
			require.NoError(t, s.db.Exec(`UPDATE users SET display_name = ? WHERE id = ?`, given, s.owner.ID).Error)
		}
		require.NoError(t, s.db.Exec(`UPDATE events SET location = ? WHERE id = ?`, given, ev).Error)

		group := tags(t, ask(s.server, "/preview/g/"+gb))
		assert.Equal(t, cleaned, group["og:title"], "%q", given)
		if named {
			assert.Equal(t, cleaned, group["og:description"], "%q", given)
		}
		event := tags(t, ask(s.server, "/preview/e/"+ev))
		assert.Equal(t, cleaned, event["og:title"], "%q", given)
		assert.True(t, strings.HasSuffix(event["og:description"], " · "+cleaned), "%q in %q", cleaned, event["og:description"])
		assert.Equal(t, "https://buygo.test/social-card.png", event["og:image"])
		assert.Len(t, event, 7)
	}
}

func TestRule_PV11_OwnAddressInTheCard(t *testing.T) {
	s := newPreviewSite(t)
	gb := s.insert("g", "T", "open", "everyone")
	ev := s.insert("e", "T", "open", "everyone")
	product := uuid.NewString() // no such product: it is not looked up
	upper := strings.ToUpper(gb)
	group, event := "https://buygo.test/g/"+gb, "https://buygo.test/e/"+ev
	for path, want := range map[string]string{
		"g/" + gb:                                       group,
		"g/" + gb + "?p=":                               group,
		"g/" + gb + "?p=" + product:                     group + "/p/" + product,
		"g/" + gb + "?p=anything":                       group,
		"g/" + gb + "?p=%22%3E%3Cscript%3E":             group,
		"g/" + gb + "?p=%7B" + product + "%7D":          group,
		"g/" + upper + "?p=" + strings.ToUpper(product): "https://buygo.test/g/" + upper + "/p/" + strings.ToUpper(product),
		"e/" + ev:                   event,
		"e/" + ev + "?p=" + product: event,
	} {
		assert.Equal(t, want, tags(t, ask(s.server, "/preview/"+path))["og:url"], path)
	}
}

// card answers every question with one preview.
type card service.Preview

func (c card) GroupBuy(context.Context, string) (*service.Preview, error) {
	p := service.Preview(c)
	return &p, nil
}
func (c card) Event(ctx context.Context, id string) (*service.Preview, error) {
	return c.GroupBuy(ctx, id)
}

// The address starts with a setting, so it is escaped like the other values.
func TestRule_PV11_AddressIsEscaped(t *testing.T) {
	const address = `https://buygo.test/"><script>&amp;`
	mux := http.NewServeMux()
	handler.NewPreviewHTTPHandler(card{PageURL: address}).Register(mux)
	id, product := uuid.NewString(), uuid.NewString()
	assert.Equal(t, address, tags(t, ask(mux, "/preview/e/"+id))["og:url"])
	assert.Equal(t, address+"/p/"+product, tags(t, ask(mux, "/preview/g/"+id+"?p="+product))["og:url"])
}
