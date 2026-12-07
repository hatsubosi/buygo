package interceptor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
)

// createTestServer creates a connect unary handler wrapped with the auth interceptor.
// The procedure name determines if it's treated as public or private.
// The handler captures the context so tests can verify that no identity is injected.
func createTestServer(procedure string, ctxChan chan context.Context) *httptest.Server {
	ai := NewAuthInterceptor()

	handler := connect.NewUnaryHandler(
		procedure,
		func(ctx context.Context, req *connect.Request[emptypb.Empty]) (*connect.Response[emptypb.Empty], error) {
			ctxChan <- ctx
			return connect.NewResponse(&emptypb.Empty{}), nil
		},
		connect.WithInterceptors(ai.NewUnaryInterceptor()),
	)

	mux := http.NewServeMux()
	mux.Handle(procedure, handler)
	return httptest.NewServer(mux)
}

// doRequest makes a POST request to the test server with an optional Authorization header.
func doRequest(t *testing.T, serverURL, procedure, authorization string) *http.Response {
	t.Helper()
	req, err := http.NewRequest("POST", serverURL+procedure, strings.NewReader("{}"))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp
}

func TestAuthInterceptor_PublicEndpoint_RunsAnonymously(t *testing.T) {
	procedure := buygov1connect.GroupBuyServiceListGroupBuysProcedure
	for _, header := range []string{"", "Bearer anything"} {
		ctxChan := make(chan context.Context, 1)
		server := createTestServer(procedure, ctxChan)

		resp := doRequest(t, server.URL, procedure, header)
		server.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode, "header %q", header)
		ctx := <-ctxChan
		_, _, ok := auth.FromContext(ctx)
		assert.False(t, ok, "no identity may be set (header %q)", header)
	}
}

func TestAuthInterceptor_NonPublicEndpoints_Unauthenticated(t *testing.T) {
	procedures := []string{
		buygov1connect.AuthServiceGetMeProcedure,              // authenticated
		buygov1connect.AuthServiceListUsersProcedure,          // sys admin
		buygov1connect.GroupBuyServiceCreateGroupBuyProcedure, // creator-level, checked in service
	}
	for _, procedure := range procedures {
		for _, header := range []string{"", "Bearer anything"} {
			ctxChan := make(chan context.Context, 1)
			server := createTestServer(procedure, ctxChan)

			resp := doRequest(t, server.URL, procedure, header)
			server.Close()

			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, "%s header %q", procedure, header)
			assert.Empty(t, ctxChan, "handler must not run for %s", procedure)
		}
	}
}

func TestAuthInterceptor_ProcedureSubstringMatchDoesNotBypassAuth(t *testing.T) {
	procedure := buygov1connect.GroupBuyServiceGetGroupBuyProcedure + "Extra"
	ctxChan := make(chan context.Context, 1)
	server := createTestServer(procedure, ctxChan)
	defer server.Close()

	resp := doRequest(t, server.URL, procedure, "")

	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	assert.Empty(t, ctxChan, "Handler should not be called")
}
