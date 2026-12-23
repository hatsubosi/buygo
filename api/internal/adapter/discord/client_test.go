package discord_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/discord"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

var (
	token = strings.Repeat("hookSECRET_-", 4)
	hook  = "https://discord.com/api/webhooks/123456789012345678/" + token
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRule_NT27_WhatIsPosted(t *testing.T) {
	var method, path, contentType string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, contentType = r.Method, r.URL.RequestURI(), r.Header.Get("Content-Type")
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	require.NoError(t, discord.New(srv.URL).Post(context.Background(), hook, "hello @everyone"))
	assert.Equal(t, http.MethodPost, method)
	assert.Equal(t, "/api/webhooks/123456789012345678/"+token, path)
	assert.Equal(t, "application/json", contentType)
	assert.Equal(t, map[string]any{"content": "hello @everyone",
		"allowed_mentions": map[string]any{"parse": []any{}}}, body)
}

// With no stand-in named, the post goes to discord.com.
func TestRule_NT27_PostsToDiscord(t *testing.T) {
	var to string
	c := discord.New("")
	c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		to = r.URL.String()
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	require.NoError(t, c.Post(context.Background(), hook, "x"))
	assert.Equal(t, hook, to)
	assert.Equal(t, 10*time.Second, c.HTTP.Timeout)
	// The address is checked again before it is used.
	to = ""
	for _, bad := range []string{"https://example.org/" + token, hook + "?x=1", ""} {
		var pe *notify.PostError
		require.ErrorAs(t, c.Post(context.Background(), bad, "x"), &pe, bad)
		assert.Equal(t, notify.PostRefused, pe.Failure)
		assert.NotContains(t, pe.Error(), token)
	}
	assert.Empty(t, to)
}

func TestRule_NT27_RepliesAreClassified(t *testing.T) {
	for _, c := range []struct {
		status     int
		retryAfter string
		failure    notify.PostFailure
		wait       time.Duration
	}{
		{429, "", notify.PostLater, 0},
		{429, "420", notify.PostLater, 7 * time.Minute},
		{429, "1.5", notify.PostLater, 1500 * time.Millisecond},
		{429, "soon", notify.PostLater, 0},
		{429, "-4", notify.PostLater, 0},
		{429, "1e30", notify.PostLater, 24 * time.Hour},
		{500, "", notify.PostUnavailable, 0},
		{503, "600", notify.PostUnavailable, 0},
		{403, "", notify.PostUnavailable, 0},
		{301, "", notify.PostRefused, 0},
		{400, "", notify.PostRefused, 0},
		{401, "", notify.PostRefused, 0},
		{404, "", notify.PostRefused, 0},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c.retryAfter != "" {
				w.Header().Set("Retry-After", c.retryAfter)
			}
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(c.status)
		}))
		err := discord.New(srv.URL).Post(context.Background(), hook, "x")
		srv.Close()
		var pe *notify.PostError
		require.ErrorAs(t, err, &pe, c.status)
		assert.Equal(t, c.failure, pe.Failure, c.status)
		assert.Equal(t, c.status, pe.Status)
		assert.Equal(t, c.wait, pe.RetryAfter, "%d %q", c.status, c.retryAfter)
		assert.NotContains(t, err.Error(), token)
	}
}

func TestRule_NT27_RedirectIsNotFollowed(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	require.Error(t, discord.New(srv.URL).Post(context.Background(), hook, "x"))
	assert.Len(t, paths, 1)
}

// A transport error says what went wrong without the address: the token is
// in its path.
func TestRule_NT27_ErrorsNeverHoldTheAddress(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()
	timeout := discord.New(slow.URL)
	timeout.HTTP.Timeout = 50 * time.Millisecond
	echo := discord.New("")
	echo.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("cannot reach " + r.URL.String())
	})
	badBase := discord.New("http://a b")
	for name, c := range map[string]*discord.Client{
		"nobody listening": discord.New(closed.URL), "timeout": timeout, "an error that quotes it": echo,
		"a request that cannot be built": badBase,
	} {
		err := c.Post(context.Background(), hook, "x")
		var pe *notify.PostError
		require.ErrorAs(t, err, &pe, name)
		assert.Equal(t, notify.PostUnavailable, pe.Failure, name)
		assert.NotContains(t, err.Error(), token, name)
		assert.NotContains(t, err.Error(), "/api/webhooks/", name)
	}
}

// endless is a reply body that never ends and counts what is read of it.
type endless struct{ read int }

func (b *endless) Read(p []byte) (int, error) { b.read += len(p); return len(p), nil }
func (b *endless) Close() error               { return nil }

func TestRule_NT27_ReplyIsReadUpToACap(t *testing.T) {
	body := &endless{}
	c := discord.New("")
	c.HTTP.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: body}, nil
	})
	require.NoError(t, c.Post(context.Background(), hook, "x"))
	assert.Equal(t, 64<<10, body.read)
}
