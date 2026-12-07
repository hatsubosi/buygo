package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	buygov1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
)

// A-13: APP_ENV unset counts as production; only "development" is development.
func TestIsDevelopment(t *testing.T) {
	for env, want := range map[string]bool{
		"":            false,
		"production":  false,
		"staging":     false,
		"development": true,
	} {
		if got := isDevelopment(env); got != want {
			t.Errorf("isDevelopment(%q) = %v, want %v", env, got, want)
		}
	}
}

// OR-18: a request message over 1 MiB is rejected by the handler itself.
func TestConnectHandlerOptions_RejectMessagesOver1MiB(t *testing.T) {
	path, h := buygov1connect.NewGroupBuyServiceHandler(
		buygov1connect.UnimplementedGroupBuyServiceHandler{}, connectHandlerOptions()...)
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := buygov1connect.NewGroupBuyServiceClient(srv.Client(), srv.URL)

	call := func(titleLen int) error {
		_, err := client.CreateGroupBuy(context.Background(), connect.NewRequest(&buygov1.CreateGroupBuyRequest{
			Settings: &buygov1.GroupBuySettings{Title: strings.Repeat("x", titleLen)},
		}))
		return err
	}

	var ce *connect.Error
	if err := call(maxRequestBytes + 1); !errors.As(err, &ce) || ce.Code() != connect.CodeResourceExhausted {
		t.Fatalf("over-limit request: err = %v, want ResourceExhausted", err)
	}
	if err := call(1000); !errors.As(err, &ce) || ce.Code() != connect.CodeUnimplemented {
		t.Fatalf("small request: err = %v, want Unimplemented (reached the handler)", err)
	}
}
