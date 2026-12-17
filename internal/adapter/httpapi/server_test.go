package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// lines is an io.Writer that hands each Write to the test as one line.
type lines chan string

func (l lines) Write(p []byte) (int, error) {
	l <- string(p)
	return len(p), nil
}

func recv(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
		return ""
	}
}

// newTransport returns a client transport whose idle connections are closed
// when the test ends. Shutdown waits up to the 5s drain for a connection
// that was dialled but never sent a request, and transports leave such
// spare connections behind.
func newTransport(t *testing.T) *http.Transport {
	tr := &http.Transport{}
	t.Cleanup(tr.CloseIdleConnections)
	return tr
}

// wireLogin follows the printed login URL with a fresh cookie jar and
// returns a client that holds the session.
func wireLogin(t *testing.T, tr http.RoundTripper, authURL *url.URL) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: tr, Jar: jar}
	resp, err := client.Get(authURL.String())
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Path != "/" || len(jar.Cookies(authURL)) != 1 {
		t.Fatalf("login: %d at %s, %d cookies", resp.StatusCode, resp.Request.URL, len(jar.Cookies(authURL)))
	}
	return client
}

// serveRun is a Serve running on a free port until its test ends.
type serveRun struct {
	url    *url.URL // the printed auth URL
	cancel context.CancelFunc
	done   chan struct{}
	err    error // Serve's result, once done is closed
}

// wait returns Serve's result.
func (r *serveRun) wait(t *testing.T) error {
	t.Helper()
	select {
	case <-r.done:
		return r.err
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return")
		return nil
	}
}

// startServe runs Serve and returns once it printed its URL (and, unless
// NoOpen, opened it).
func startServe(t *testing.T, a *app.App, o ServeOptions) *serveRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &serveRun{cancel: cancel, done: make(chan struct{})}
	out := make(lines, 8)
	opened := make(chan string, 1)
	o.Out = out
	if o.Open == nil {
		o.Open = func(u string) error { opened <- u; return nil }
	}
	go func() {
		defer close(r.done)
		r.err = Serve(ctx, a, o)
	}()
	t.Cleanup(func() {
		cancel()
		if err := r.wait(t); err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	line := recv(t, out)
	raw, ok := strings.CutPrefix(line, "artio UI: ")
	if !ok || !strings.HasSuffix(raw, "\n") {
		t.Fatalf("printed %q", line)
	}
	u, err := url.Parse(strings.TrimSuffix(raw, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !o.NoOpen {
		if got := recv(t, opened); got != u.String() {
			t.Fatalf("opened %q, printed %q", got, u)
		}
	}
	r.url = u
	return r
}

func TestServe_DevFlagRejectedInRelease(t *testing.T) {
	if devAllowed {
		t.Skip("dev build")
	}
	var out bytes.Buffer
	err := Serve(context.Background(), newFixture(t).app, ServeOptions{
		Dev: true, Out: &out,
		Open: func(string) error { t.Error("opened a browser"); return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "dev mode requires a dev build") {
		t.Fatalf("err = %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("printed %q", out.String())
	}
}

func TestServe_DevFlagAcceptedInDevBuild(t *testing.T) {
	if !devAllowed {
		t.Skip("release build")
	}
	ctx, cancel := context.WithCancel(context.Background())
	out := make(lines, 8)
	errc := make(chan error, 1)
	go func() {
		errc <- Serve(ctx, newFixture(t).app, ServeOptions{Dev: true, NoOpen: true, Out: out})
	}()
	main := recv(t, out)
	if !strings.HasPrefix(main, "artio UI: http://127.0.0.1:") {
		t.Fatalf("line %q", main)
	}
	dev := recv(t, out)
	if !strings.HasPrefix(dev, "artio dev UI: http://localhost:5173/auth?token=") {
		t.Fatalf("line %q", dev)
	}
	// Each URL carries its own single-use token.
	mainURL, err := url.Parse(strings.TrimSpace(strings.TrimPrefix(main, "artio UI: ")))
	if err != nil {
		t.Fatal(err)
	}
	devURL, err := url.Parse(strings.TrimSpace(strings.TrimPrefix(dev, "artio dev UI: ")))
	if err != nil {
		t.Fatal(err)
	}
	if mt, dt := mainURL.Query().Get("token"), devURL.Query().Get("token"); len(mt) != 43 || len(dt) != 43 || mt == dt {
		t.Fatal("the dev URL must carry its own 43-char token")
	}
	cancel()
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

// TestServe_TwoServersOneBrowser pins I5: browsers scope cookies by host,
// not port, so two artio servers on 127.0.0.1 share one cookie jar. Each
// server names its cookie after its port, so logging in to the second
// does not log the browser out of the first.
func TestServe_TwoServersOneBrowser(t *testing.T) {
	f := newFixture(t)
	first := startServe(t, f.app, ServeOptions{DistFS: f.dist})
	second := startServe(t, f.app, ServeOptions{DistFS: f.dist})
	if first.url.Host == second.url.Host {
		t.Fatalf("both servers on %s", first.url.Host)
	}
	client := wireLogin(t, newTransport(t), first.url)
	resp, err := client.Get(second.url.String())
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	for _, u := range []*url.URL{first.url, second.url} {
		resp, err := client.Get("http://" + u.Host + "/api/v1/tools")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s after both logins: %d", u.Host, resp.StatusCode)
		}
	}
	names := map[string]bool{}
	for _, c := range client.Jar.Cookies(first.url) {
		names[c.Name] = true
	}
	if !names["artio_session_"+first.url.Port()] || !names["artio_session_"+second.url.Port()] {
		t.Fatalf("cookies %v", names)
	}
}

// TestServe_EndToEnd drives a real listener with a real client: the printed
// URL logs in, the cookie opens the API, %2F ids arrive decoded, and the
// checks hold on the wire.
func TestServe_EndToEnd(t *testing.T) {
	f := newFixture(t)
	run := startServe(t, f.app, ServeOptions{DistFS: f.dist})
	authURL := run.url
	if authURL.Scheme != "http" || authURL.Hostname() != "127.0.0.1" || authURL.Path != "/auth" || len(authURL.Query().Get("token")) != 43 {
		t.Fatalf("auth URL %q", authURL)
	}
	base := "http://" + authURL.Host
	tr := newTransport(t)

	// Without the cookie: 401.
	resp, err := (&http.Client{Transport: tr}).Get(base + "/api/v1/tools")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no cookie: %d", resp.StatusCode)
	}

	// Log in: 303 to /, which serves the UI, and the jar keeps the cookie.
	client := wireLogin(t, tr, authURL)
	token := authURL.Query().Get("token")
	if c := client.Jar.Cookies(authURL)[0]; c.Value == token || len(c.Value) != 43 {
		t.Fatal("the session cookie must be a fresh 43-char value, not the token")
	}

	// The same browser reopening the link lands on the UI again.
	resp, err = client.Get(authURL.String())
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Path != "/" {
		t.Fatalf("relogin: %d at %s", resp.StatusCode, resp.Request.URL)
	}
	// Any other browser is refused: the link is spent.
	resp, err = (&http.Client{Transport: tr}).Get(authURL.String())
	if err != nil {
		t.Fatal(err)
	}
	var used struct{ Detail string }
	_ = json.NewDecoder(resp.Body).Decode(&used)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || used.Detail != "this login link was already used; restart artio serve for a new one" {
		t.Fatalf("second browser: %d %q", resp.StatusCode, used.Detail)
	}
	// The token is no session cookie.
	req, _ := http.NewRequest(http.MethodGet, base+"/api/v1/tools", nil)
	req.Header.Set("Cookie", sessionCookiePrefix+authURL.Port()+"="+token)
	resp, err = (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token as cookie: %d", resp.StatusCode)
	}

	send := func(method, path, origin, host string) int {
		t.Helper()
		req, err := http.NewRequest(method, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if host != "" {
			req.Host = host
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := send("GET", "/api/v1/tools", "", ""); code != http.StatusOK {
		t.Fatalf("with cookie: %d", code)
	}
	if code := send("GET", "/api/v1/tools", "", "evil.com:"+authURL.Port()); code != http.StatusForbidden {
		t.Fatalf("foreign host: %d", code)
	}
	if code := send("POST", "/api/v1/tools/pi/plugins/p1@m1/enable", "http://evil.com", ""); code != http.StatusForbidden {
		t.Fatalf("cross-origin POST: %d", code)
	}
	if code := send("POST", "/api/v1/tools/pi/plugins/npm:@foo%2Fpi-tools@1.0.0/enable", base, ""); code != http.StatusOK {
		t.Fatalf("same-origin POST: %d", code)
	}
	if calls := f.plugins.CallLog(); !slices.Equal(calls, []string{"SetEnabled npm:@foo/pi-tools@1.0.0 true"}) {
		t.Fatalf("plugin calls %q", calls)
	}

	tr.CloseIdleConnections()
	run.cancel()
	if err := run.wait(t); err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestServe_NoOpenDoesNotOpen(t *testing.T) {
	var opens atomic.Int32
	f := newFixture(t)
	run := startServe(t, f.app, ServeOptions{
		NoOpen: true,
		Open:   func(string) error { opens.Add(1); return nil },
	})
	resp, err := (&http.Client{Transport: newTransport(t)}).Get("http://" + run.url.Host + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || opens.Load() != 0 {
		t.Fatalf("status %d, opens %d", resp.StatusCode, opens.Load())
	}
}

func TestServe_OpenFailureKeepsServing(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(lines, 8)
	errc := make(chan error, 1)
	go func() {
		errc <- Serve(ctx, f.app, ServeOptions{Out: out, Open: func(string) error { return errNoBrowser }})
	}()
	recv(t, out) // the URL
	if l := recv(t, out); !strings.Contains(l, "could not open a browser") {
		t.Fatalf("line %q", l)
	}
	cancel()
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

var errNoBrowser = errors.New("no browser here")

func TestListen_LoopbackOnlyAndFallsBackWhenBusy(t *testing.T) {
	busy, port := occupy(t)
	defer func() { _ = busy.Close() }()

	ln, err := listen(port)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().(*net.TCPAddr)
	if !addr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("bound %s, want 127.0.0.1", addr.IP)
	}
	if addr.Port <= port || addr.Port > port+20 {
		t.Fatalf("port %d, want one of %d+1..%d", addr.Port, port, port+20)
	}
}

func TestListen_OtherErrorsDoNotFallBack(t *testing.T) {
	if _, err := listen(70000); err == nil || !strings.Contains(err.Error(), "70000") {
		t.Fatalf("err = %v", err)
	}
}

// occupy binds a free loopback port whose next 20 are valid ports too. It
// picks the candidates itself, below the ports the OS hands out on its own
// (49152 and up on macOS, 32768 and up on Linux): macOS hands those out in
// order, and near the top of its range every one is above 65515.
func occupy(t *testing.T) (net.Listener, int) {
	t.Helper()
	for range 50 {
		p := 10000 + rand.IntN(20000) //nolint:gosec // G404: a port number, not a secret
		if ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p)); err == nil {
			return ln, p
		}
	}
	t.Fatal("no free port between 10000 and 29999")
	return nil, 0
}

// blockingPlugins holds Update until release is closed and records whether
// the request's context was cancelled meanwhile.
type blockingPlugins struct {
	*apptest.FakePlugins
	entered   chan struct{}
	release   chan struct{}
	cancelled atomic.Bool
}

func (b *blockingPlugins) Update(ctx context.Context, id string) (domain.OpResult, error) {
	close(b.entered)
	<-b.release
	b.cancelled.Store(ctx.Err() != nil)
	return b.FakePlugins.Update(ctx, id)
}

// TestServe_DrainsInFlightRequests: cancelling Serve's context (SIGINT)
// lets a running mutation finish with its context intact, then stops.
func TestServe_DrainsInFlightRequests(t *testing.T) {
	bp := &blockingPlugins{
		FakePlugins: &apptest.FakePlugins{Plugins: []domain.Plugin{{ID: "p1@m1"}}},
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	adapter := &blockingAdapter{
		FakeAdapter: &apptest.FakeAdapter{Tool: domain.Tool{ID: domain.Pi, Detected: true, Capabilities: allCaps()}},
		plugins:     bp,
	}
	a := app.New(app.NewRegistry(adapter),
		&apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}, &apptest.FakeUpdateCache{}, apptest.FixedClock{T: testNow})

	run := startServe(t, a, ServeOptions{NoOpen: true})
	authURL := run.url
	base := "http://" + authURL.Host
	client := wireLogin(t, newTransport(t), authURL)
	req, _ := http.NewRequest(http.MethodPost, base+"/api/v1/tools/pi/plugins/p1@m1/update", nil)
	req.Header.Set("Origin", base)
	status := make(chan int, 1)
	go func() {
		resp, err := client.Do(req)
		if err != nil {
			status <- -1
			return
		}
		_ = resp.Body.Close()
		status <- resp.StatusCode
	}()

	<-bp.entered
	run.cancel()
	time.Sleep(100 * time.Millisecond) // Serve is now shutting down
	close(bp.release)

	if code := <-status; code != http.StatusOK {
		t.Fatalf("in-flight request: %d", code)
	}
	if bp.cancelled.Load() {
		t.Fatal("shutdown cancelled the in-flight request's context")
	}
	if err := run.wait(t); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if _, err := client.Get(base + "/"); err == nil {
		t.Fatal("still serving after shutdown")
	}
}

// blockingAdapter is a FakeAdapter whose plugin port is a blockingPlugins.
type blockingAdapter struct {
	*apptest.FakeAdapter
	plugins *blockingPlugins
}

func (b *blockingAdapter) Plugins() port.PluginPort { return b.plugins }
