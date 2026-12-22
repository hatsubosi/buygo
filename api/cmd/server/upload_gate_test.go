package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
)

func admitAll(http.ResponseWriter, *http.Request) (string, bool) { return "", true }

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
	h := uploadGate(func(w http.ResponseWriter, _ *http.Request) (string, bool) {
		w.WriteHeader(http.StatusUnauthorized)
		return "", false
	}, nil, 1, time.Second, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("reached the service") }))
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
	h := uploadGate(admitAll, nil, 1, 50*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "上傳圖片的人太多") {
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
	srv := httptest.NewServer(uploadGate(admitAll, nil, maxUploadsAtOnce, time.Second, rpc))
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

// holdSlots sends n uploads that the service keeps until the returned
// function is called, and returns once all n are inside.
func holdSlots(t *testing.T, url string, n int, entered chan struct{}) (release func()) {
	t.Helper()
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			resp, err := http.Post(url, "application/json", strings.NewReader("{}"))
			if err == nil {
				_ = resp.Body.Close()
			}
		})
	}
	for range n {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("the held uploads did not get in")
		}
	}
	return wg.Wait
}

// newUploadTestServer serves handler with the production time limits; the
// wait for a slot is the one the test passes.
func newUploadTestServer(h http.Handler) *httptest.Server {
	srv := httptest.NewUnstartedServer(h)
	prod := newHTTPServer("", nil)
	srv.Config.ReadHeaderTimeout = prod.ReadHeaderTimeout
	srv.Config.ReadTimeout = prod.ReadTimeout
	srv.Config.WriteTimeout = prod.WriteTimeout
	srv.Config.IdleTimeout = prod.IdleTimeout
	srv.Start()
	return srv
}

// TestRule_UP03_WaitingUploadIsAnsweredInTime: an upload that cannot get a
// slot is answered ResourceExhausted (429) with Retry-After after the wait,
// and the wait ends before the server's read and write limits, so the answer
// is sent and not cut off with the connection.
func TestRule_UP03_WaitingUploadIsAnsweredInTime(t *testing.T) {
	t.Run("the wait ends well before the server's time limits", func(t *testing.T) {
		prod := newHTTPServer("", nil)
		if uploadWait != 20*time.Second {
			t.Errorf("uploadWait = %v", uploadWait)
		}
		for name, limit := range map[string]time.Duration{"read": prod.ReadTimeout, "write": prod.WriteTimeout} {
			if uploadWait+uploadWaitMargin > limit {
				t.Errorf("uploadWait %v is not %v inside the %s timeout %v", uploadWait, uploadWaitMargin, name, limit)
			}
		}
	})

	t.Run("a full gate answers 429 with the message and Retry-After", func(t *testing.T) {
		entered, leave := make(chan struct{}, maxUploadsAtOnce), make(chan struct{})
		var once sync.Once
		unblock := func() { once.Do(func() { close(leave) }) }
		gate := uploadGate(admitAll, nil, maxUploadsAtOnce, 300*time.Millisecond, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			entered <- struct{}{}
			<-leave
		}))
		srv := newUploadTestServer(gate)
		t.Cleanup(srv.Close)
		t.Cleanup(func() { unblock() })
		release := holdSlots(t, srv.URL, maxUploadsAtOnce, entered)
		t.Cleanup(release)
		t.Cleanup(unblock)

		started := time.Now()
		resp, err := http.Post(srv.URL, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if waited := time.Since(started); waited < 250*time.Millisecond || waited > 3*time.Second {
			t.Errorf("answered after %v", waited)
		}
		if resp.StatusCode != http.StatusTooManyRequests {
			t.Errorf("status = %d", resp.StatusCode)
		}
		if got := resp.Header.Get("Retry-After"); got != "5" {
			t.Errorf("Retry-After = %q", got)
		}
		if !strings.Contains(string(body), "resource_exhausted") || !strings.Contains(string(body), "上傳圖片的人太多，請稍後再試") {
			t.Errorf("body = %s", body)
		}
	})

	t.Run("a slot freed during the wait lets the upload through", func(t *testing.T) {
		entered, leave := make(chan struct{}, maxUploadsAtOnce), make(chan struct{})
		var once sync.Once
		unblock := func() { once.Do(func() { close(leave) }) }
		gate := uploadGate(admitAll, nil, maxUploadsAtOnce, 5*time.Second, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Late") != "" {
				w.WriteHeader(http.StatusOK)
				return
			}
			entered <- struct{}{}
			<-leave
		}))
		srv := newUploadTestServer(gate)
		t.Cleanup(srv.Close)
		t.Cleanup(func() { unblock() })
		release := holdSlots(t, srv.URL, maxUploadsAtOnce, entered)
		t.Cleanup(release)
		t.Cleanup(unblock)

		go func() { time.Sleep(200 * time.Millisecond); unblock() }()
		req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader("{}"))
		req.Header.Set("X-Late", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("status = %d", resp.StatusCode)
		}
		unblock()
	})

	t.Run("an upload that waited in vain takes no unit of the daily count", func(t *testing.T) {
		const day = 24 * time.Hour
		counter := memory.NewWindowCounter(maxUploadsAtOnce+1, day)
		take := func() bool {
			ok, _ := counter.Take(context.Background(), "u", time.Now())
			return ok
		}
		entered, leave := make(chan struct{}, maxUploadsAtOnce), make(chan struct{})
		var once sync.Once
		unblock := func() { once.Do(func() { close(leave) }) }
		gate := uploadGate(admitAll, nil, maxUploadsAtOnce, 200*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !take() { // what UploadImage does once the body is read
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if r.Header.Get("X-Late") != "" {
				return
			}
			entered <- struct{}{}
			<-leave
		}))
		srv := newUploadTestServer(gate)
		t.Cleanup(srv.Close)
		t.Cleanup(func() { unblock() })
		release := holdSlots(t, srv.URL, maxUploadsAtOnce, entered)
		t.Cleanup(release)
		t.Cleanup(unblock)

		resp, err := http.Post(srv.URL, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("the ninth: status = %d", resp.StatusCode)
		}
		unblock()

		// Eight units are used; the refused one left the ninth.
		if !take() {
			t.Error("the upload that waited in vain used a unit of the count")
		}
		if take() {
			t.Error("more than the limit was taken")
		}
	})
}

// bodyCounter counts the bytes the handlers below read of a request.
type bodyCounter struct {
	io.ReadCloser
	n *atomic.Int64
}

func (b bodyCounter) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n.Add(int64(n))
	return n, err
}

// postUnfinished sends a request whose body never ends (until the test lets it
// go), with the given Content-Length (-1: chunked), and returns the answer
// the server gives while the body is still unsent, and how long it took.
func postUnfinished(t *testing.T, url string, contentLength int64, feed io.Reader) (status int, body string, took time.Duration) {
	t.Helper()
	pr, pw := io.Pipe()
	defer pw.Close()
	if feed != nil {
		go func() { _, err := io.Copy(pw, feed); pw.CloseWithError(err) }()
	}
	req, err := http.NewRequest(http.MethodPost, url, pr)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = contentLength
	req.Header.Set("Content-Type", "application/json")
	started := time.Now()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("no answer: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), time.Since(started)
}

// zeros is an endless body.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// TestRule_UP02_RefusedFromHeadersWithoutReadingTheBody: a refusal the
// headers are enough for is sent at once, with none of the body read and no
// wait for a slot: not signed in, not allowed to upload, today's count used
// up, a Content-Length over the request ceiling. The body below never ends,
// so reading it would show.
// closeNow ends the connections first, so a handler stuck reading a body
// that never ends (a failing test) does not hold Close.
func closeNow(srv *httptest.Server) {
	srv.CloseClientConnections()
	srv.Close()
}

func TestRule_UP02_RefusedFromHeadersWithoutReadingTheBody(t *testing.T) {
	refuse := func(status int, code string) func(http.ResponseWriter, *http.Request) (string, bool) {
		return func(w http.ResponseWriter, r *http.Request) (string, bool) {
			err := connect.NewError(map[int]connect.Code{401: connect.CodeUnauthenticated, 403: connect.CodePermissionDenied, 429: connect.CodeResourceExhausted}[status], errors.New(code))
			_ = connect.NewErrorWriter().Write(w, r, err)
			return "", false
		}
	}
	var read atomic.Int64
	serve := func(admit func(http.ResponseWriter, *http.Request) (string, bool), atOnce int) *httptest.Server {
		var reached atomic.Bool
		gate := uploadGate(admit, nil, atOnce, time.Minute, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
		srv := newUploadTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = bodyCounter{r.Body, &read}
			gate.ServeHTTP(w, r)
		}))
		t.Cleanup(func() { closeNow(srv) })
		return srv
	}
	maxBody := int64(maxUploadRequestBytes)

	for name, tt := range map[string]struct {
		admit  func(http.ResponseWriter, *http.Request) (string, bool)
		length int64
		status int
		text   string
	}{
		"not signed in":       {refuse(401, "login required"), maxBody, 401, "login required"},
		"not allowed":         {refuse(403, "permission denied"), maxBody, 403, "permission denied"},
		"daily count used up": {refuse(429, "今天的上傳次數已達上限"), 1 << 20, 429, "今天的上傳次數已達上限"},
		// A Content-Length over the ceiling, from someone who may upload.
		"too large by Content-Length": {admitAll, maxBody + 1, 429, uploadTooLarge},
		// Not signed in beats too large: nothing about the size is told to
		// someone who may not upload.
		"not signed in and too large": {refuse(401, "login required"), maxBody + 1, 401, "login required"},
	} {
		t.Run(name, func(t *testing.T) {
			read.Store(0)
			// One slot, held by no one: a refusal must not wait for one either.
			srv := serve(tt.admit, 1)
			status, body, took := postUnfinished(t, srv.URL, tt.length, nil)
			if status != tt.status || !strings.Contains(body, tt.text) {
				t.Errorf("answer = %d %s", status, body)
			}
			if took > 2*time.Second {
				t.Errorf("answered after %v", took)
			}
			if n := read.Load(); n != 0 {
				t.Errorf("read %d bytes of the body", n)
			}
		})
	}

	t.Run("a refusal does not wait for a slot", func(t *testing.T) {
		entered, leave := make(chan struct{}, 1), make(chan struct{})
		var once sync.Once
		gate := uploadGate(func(w http.ResponseWriter, r *http.Request) (string, bool) {
			if r.Header.Get("X-Refuse") == "" {
				return "", true
			}
			return refuse(401, "login required")(w, r)
		}, nil, 1, time.Minute, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { entered <- struct{}{}; <-leave }))
		srv := newUploadTestServer(gate)
		t.Cleanup(func() { closeNow(srv) })
		t.Cleanup(func() { once.Do(func() { close(leave) }) })
		go func() { _, _ = http.Post(srv.URL, "application/json", strings.NewReader("{}")) }()
		<-entered // the only slot is taken

		req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader("{}"))
		req.Header.Set("X-Refuse", "1")
		req.Header.Set("Content-Type", "application/json")
		started := time.Now()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 401 || time.Since(started) > 2*time.Second {
			t.Errorf("status %d after %v", resp.StatusCode, time.Since(started))
		}
	})

	t.Run("a body with no Content-Length is cut at the ceiling with the same message", func(t *testing.T) {
		read.Store(0)
		_, rpc := buygov1connect.NewUploadServiceHandler(&sizeUploader{}, handlerOptions(maxUploadRequestBytes)...)
		real := newUploadTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = bodyCounter{r.Body, &read}
			uploadGate(admitAll, nil, maxUploadsAtOnce, time.Second, rpc).ServeHTTP(w, r)
		}))
		t.Cleanup(func() { closeNow(real) })
		status, body, _ := postUnfinished(t, real.URL+buygov1connect.UploadServiceUploadImageProcedure, -1, zeros{})
		if status != http.StatusTooManyRequests || !strings.Contains(body, uploadTooLarge) {
			t.Errorf("answer = %d %s", status, body)
		}
		if n := read.Load(); n < maxBody || n > maxBody+(1<<20) {
			t.Errorf("read %d bytes; the ceiling is %d", n, maxBody)
		}
	})

	t.Run("the same message for a Content-Length over the ceiling on the real handler", func(t *testing.T) {
		_, rpc := buygov1connect.NewUploadServiceHandler(&sizeUploader{}, handlerOptions(maxUploadRequestBytes)...)
		srv := newUploadTestServer(uploadGate(admitAll, nil, maxUploadsAtOnce, time.Second, rpc))
		t.Cleanup(func() { closeNow(srv) })
		status, body, _ := postUnfinished(t, srv.URL+buygov1connect.UploadServiceUploadImageProcedure, maxBody+1, nil)
		if status != http.StatusTooManyRequests || !strings.Contains(body, uploadTooLarge) || !strings.Contains(body, "resource_exhausted") {
			t.Errorf("answer = %d %s", status, body)
		}
	})
}

// A refusal made while the client is still sending a big body reaches it,
// on one keep-alive connection that net/http then closes: the client sees the
// status, not a broken connection, and a next request works.
func TestRule_UP02_RefusalReachesAClientThatIsStillSending(t *testing.T) {
	refuse := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		_ = connect.NewErrorWriter().Write(w, r, connect.NewError(connect.CodeUnauthenticated, errors.New("login required")))
		return "", false
	}
	srv := newUploadTestServer(uploadGate(refuse, nil, 1, time.Second, http.NotFoundHandler()))
	t.Cleanup(func() { closeNow(srv) })
	client := &http.Client{Timeout: 10 * time.Second}
	const size = 40 << 20
	for i := range 3 {
		req, _ := http.NewRequest(http.MethodPost, srv.URL, io.LimitReader(zeros{}, size))
		req.ContentLength = size
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("request %d: no answer: %v", i, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("request %d: status %d", i, resp.StatusCode)
		}
	}
}

// userGate is a gate for UP-04: the caller is named by the X-User header, up
// to eight uploads may run at once in all, and a user's third waits 50 ms. The
// service holds every request until its context ends or leave is closed;
// entered gets one value per request that reached it.
func userGate(t *testing.T) (h http.Handler, entered chan string, leave chan struct{}) {
	t.Helper()
	entered, leave = make(chan string, 16), make(chan struct{})
	h = uploadGate(func(_ http.ResponseWriter, r *http.Request) (string, bool) {
		return r.Header.Get("X-User"), true
	}, memory.NewSeats(maxUploadsPerUser), maxUploadsAtOnce, 50*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- r.Header.Get("X-User")
		select {
		case <-leave:
		case <-r.Context().Done():
		}
	}))
	return h, entered, leave
}

func serveAs(h http.Handler, ctx context.Context, user string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("image")).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-User", user)
	h.ServeHTTP(w, r)
	return w
}

// hold starts n requests of user and waits until all reached the service.
func hold(t *testing.T, h http.Handler, entered chan string, ctx context.Context, user string, n int) (wait func()) {
	t.Helper()
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() { defer wg.Done(); serveAs(h, ctx, user) }()
	}
	for range n {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("a held upload did not get in")
		}
	}
	return wg.Wait
}

// TestRule_UP04_ThirdUploadOfOneUserIsRefused: a user holds at most two seats;
// the third is told what UP-03 tells (429, Retry-After, ResourceExhausted)
// after the same wait, with its body unread; others are not affected, and a
// seat given back can be taken again.
func TestRule_UP04_ThirdUploadOfOneUserIsRefused(t *testing.T) {
	h, entered, leave := userGate(t)
	ctx1, end1 := context.WithCancel(context.Background())
	defer end1()
	first := hold(t, h, entered, ctx1, "alice", 1)
	second := hold(t, h, entered, context.Background(), "alice", 1)

	body := &countedBody{Reader: strings.NewReader("image")}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", body)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-User", "alice")
	h.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != uploadRetryAfter || !strings.Contains(w.Body.String(), "resource_exhausted") || !strings.Contains(w.Body.String(), "同時上傳") {
		t.Fatalf("third upload of alice: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if n := body.n.Load(); n != 0 {
		t.Fatalf("read %d bytes while refusing", n)
	}
	select {
	case u := <-entered:
		t.Fatalf("the refused upload of %s reached the service", u)
	default:
	}

	// Another user is admitted while alice holds two.
	bob := hold(t, h, entered, context.Background(), "bob", 2)

	// One of alice's ends: she is admitted again.
	end1()
	first()
	again := hold(t, h, entered, context.Background(), "alice", 1)

	close(leave)
	second()
	bob()
	again()
}

// A caller with no name is not held to the cap: the gate keeps to the global
// limit for it.
func TestRule_UP04_NoNameNoCap(t *testing.T) {
	h, entered, leave := userGate(t)
	wait := hold(t, h, entered, context.Background(), "", 4)
	close(leave)
	wait()
}

// TestRule_UP04_SeatIsGivenBackWhenTheRequestFails: a request that panics,
// one that is cancelled while it runs, and one that gave up waiting leave no
// seat taken.
func TestRule_UP04_SeatIsGivenBackWhenTheRequestFails(t *testing.T) {
	h, entered, leave := userGate(t)
	defer close(leave)

	// Cancelled while running.
	ctx, cancel := context.WithCancel(context.Background())
	wait := hold(t, h, entered, ctx, "alice", 2)
	cancel()
	wait()

	// Gave up waiting for a seat: alice holds two, the third times out, then
	// the two end.
	ctx2, cancel2 := context.WithCancel(context.Background())
	wait = hold(t, h, entered, ctx2, "alice", 2)
	if w := serveAs(h, context.Background(), "alice"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("third: %d", w.Code)
	}
	cancel2()
	wait()

	// Panicking requests, more than the cap, one after the other.
	panicking := uploadGate(func(_ http.ResponseWriter, r *http.Request) (string, bool) {
		return "alice", true
	}, memory.NewSeats(maxUploadsPerUser), maxUploadsAtOnce, 50*time.Millisecond, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	for i := range maxUploadsPerUser + 2 {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("request %d did not panic: it was refused, so a seat was left taken", i)
				}
			}()
			serveAs(panicking, context.Background(), "alice")
		}()
	}

	// After all of it alice has both seats.
	hold(t, h, entered, context.Background(), "alice", maxUploadsPerUser)
}

// TestRule_UP04_SeatIsGivenBackWhenTheSharedSlotTimesOut: a user who took a
// seat and then gave up waiting for a shared slot (UP-03's answer, not UP-04's)
// holds no seat afterwards.
func TestRule_UP04_SeatIsGivenBackWhenTheSharedSlotTimesOut(t *testing.T) {
	const shared = 2
	entered, leave := make(chan string, 16), make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(leave) }) }
	defer free()
	h := uploadGate(func(_ http.ResponseWriter, r *http.Request) (string, bool) {
		return r.Header.Get("X-User"), true
	}, memory.NewSeats(maxUploadsPerUser), shared, 50*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- r.Header.Get("X-User")
		select {
		case <-leave:
		case <-r.Context().Done():
		}
	}))

	// Other users fill every shared slot.
	others := hold(t, h, entered, context.Background(), "other", shared)

	// X gets a user seat, then times out on the shared slot; twice, so that a
	// seat left taken each time would be all of X's.
	for i := range maxUploadsPerUser {
		w := serveAs(h, context.Background(), "x")
		if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "上傳圖片的人太多") || strings.Contains(w.Body.String(), "同時上傳") {
			t.Fatalf("try %d, x with the shared slots full: %d %s", i, w.Code, w.Body)
		}
	}

	// The shared slots are free again: X is admitted, so no seat was left.
	free()
	others()
	// leave is closed, so the service returns at once.
	var refused atomic.Int32
	var wg sync.WaitGroup
	for range maxUploadsPerUser + 1 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w := serveAs(h, context.Background(), "x"); w.Code != http.StatusOK {
				refused.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := refused.Load(); n != 0 {
		t.Fatalf("%d uploads of x were refused after the shared slots were free", n)
	}
}
