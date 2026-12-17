package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
)

func admitAll(http.ResponseWriter, *http.Request) bool { return true }

// countedBody counts what is read of it.
type countedBody struct {
	io.Reader
	n atomic.Int64
}

func (b *countedBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.n.Add(int64(n))
	return n, err
}

func TestUploadGate_RefusedNeverReachesTheService(t *testing.T) {
	h := uploadGate(func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}, 1, time.Second, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("reached the service") }))
	for range 3 { // a refusal takes no turn
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("image")))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d", w.Code)
		}
	}
}

func TestUploadGate_OthersWaitWithTheirBodyUnread(t *testing.T) {
	entered, leave := make(chan struct{}), make(chan struct{})
	h := uploadGate(admitAll, 1, 50*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-leave
	}))
	send := func(body io.Reader) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/", body)
		r.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, r)
		return w
	}
	done := make(chan struct{})
	go func() { defer close(done); send(nil) }()
	<-entered

	body := &countedBody{Reader: strings.NewReader("image")}
	w := send(body)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "上傳圖片的人太多") {
		t.Fatalf("answer = %d %s", w.Code, w.Body)
	}
	if n := body.n.Load(); n != 0 {
		t.Fatalf("read %d bytes while waiting", n)
	}

	leave <- struct{}{}
	<-done
	go func() { <-entered; leave <- struct{}{} }()
	if w := send(nil); w.Code != http.StatusOK {
		t.Fatalf("after the first one left: %d", w.Code)
	}
}

// sizeUploader answers with the size of what arrived.
type sizeUploader struct{ got atomic.Int64 }

func (s *sizeUploader) UploadImage(_ context.Context, r *connect.Request[v1.UploadImageRequest]) (*connect.Response[v1.UploadImageResponse], error) {
	s.got.Store(int64(len(r.Msg.Image)))
	return connect.NewResponse(&v1.UploadImageResponse{}), nil
}

// A 10 MiB image fits both as binary and as JSON; a request over 14 MiB does
// not. The longer time limits work on a real connection.
func TestUploadGate_RequestSize(t *testing.T) {
	svc := &sizeUploader{}
	_, rpc := buygov1connect.NewUploadServiceHandler(svc, handlerOptions(maxUploadRequestBytes)...)
	srv := httptest.NewServer(uploadGate(admitAll, maxUploadsAtOnce, time.Second, rpc))
	defer srv.Close()
	binary := buygov1connect.NewUploadServiceClient(srv.Client(), srv.URL)
	json := buygov1connect.NewUploadServiceClient(srv.Client(), srv.URL, connect.WithProtoJSON())

	for name, c := range map[string]buygov1connect.UploadServiceClient{"binary": binary, "JSON": json} {
		if _, err := c.UploadImage(context.Background(), connect.NewRequest(&v1.UploadImageRequest{Image: make([]byte, 10<<20)})); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := svc.got.Load(); got != 10<<20 {
			t.Fatalf("%s: got %d bytes", name, got)
		}
	}
	_, err := binary.UploadImage(context.Background(), connect.NewRequest(&v1.UploadImageRequest{Image: make([]byte, 14<<20)}))
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("over the limit: %v", err)
	}
}
