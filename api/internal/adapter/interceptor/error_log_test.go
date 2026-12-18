package interceptor_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

const stubProcedure = "/buygo.v1.StubService/Fail"

// lockedBuffer is a log sink the handler goroutine and the test share.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// callFailing serves a procedure whose handler returns err behind the error
// log interceptor, calls it, and returns the client's error and the log.
func callFailing(t *testing.T, err error) (error, string) {
	t.Helper()
	logs := &lockedBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	mux := http.NewServeMux()
	mux.Handle(stubProcedure, connect.NewUnaryHandler(stubProcedure,
		func(context.Context, *connect.Request[emptypb.Empty]) (*connect.Response[emptypb.Empty], error) {
			return nil, err
		}, connect.WithInterceptors(interceptor.NewErrorLog())))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	client := connect.NewClient[emptypb.Empty, emptypb.Empty](srv.Client(), srv.URL+stubProcedure)
	_, cerr := client.CallUnary(context.Background(), connect.NewRequest(&emptypb.Empty{}))
	require.Error(t, cerr)
	return cerr, logs.String()
}

// A-17: an unexpected error is logged once, with the procedure, at error level.
func TestErrorLog_UnexpectedErrorIsLoggedOnce(t *testing.T) {
	raw := errors.New("ERROR: bigint out of range (SQLSTATE 22003)")
	hidden := connect.NewError(connect.CodeInternal, &domainerr.Unexpected{Cause: fmt.Errorf("list orders: %w", raw)})

	cerr, logs := callFailing(t, hidden)

	assert.Equal(t, connect.CodeInternal, connect.CodeOf(cerr))
	assert.NotContains(t, cerr.Error(), "bigint")
	assert.Equal(t, 1, bytes.Count([]byte(logs), []byte("\n")), "one line: %s", logs)
	assert.Contains(t, logs, "level=ERROR")
	assert.Contains(t, logs, stubProcedure)
	assert.Contains(t, logs, "bigint out of range")
}

// An error that is not a Connect error at all would reach the client as
// Unknown with its text: it is hidden and logged the same way.
func TestErrorLog_PlainErrorIsHiddenAndLogged(t *testing.T) {
	cerr, logs := callFailing(t, errors.New("dial tcp 10.0.0.5:5432: refused"))

	assert.Equal(t, connect.CodeInternal, connect.CodeOf(cerr))
	assert.NotContains(t, cerr.Error(), "10.0.0.5")
	assert.Contains(t, logs, "level=ERROR")
	assert.Contains(t, logs, "10.0.0.5")
}

func TestErrorLog_OtherErrorsAreNotLogged(t *testing.T) {
	for name, err := range map[string]error{
		"not found": connect.NewError(connect.CodeNotFound, errors.New("no such group buy")),
		"canceled":  connect.NewError(connect.CodeCanceled, errors.New("已取消")),
		"timeout":   connect.NewError(connect.CodeDeadlineExceeded, errors.New("逾時")),
	} {
		t.Run(name, func(t *testing.T) {
			cerr, logs := callFailing(t, err)
			assert.Equal(t, connect.CodeOf(err), connect.CodeOf(cerr))
			assert.Empty(t, logs)
		})
	}
}
