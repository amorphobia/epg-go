package collect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
)

func TestProxyEnvironment(t *testing.T) {
	// net/http caches the environment on first use. Isolate it from the
	// other tests, which also make requests through the default transport.
	if os.Getenv("EPG_TEST_PROXY_CHILD") != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestProxyEnvironment$")
		cmd.Env = append(os.Environ(), "EPG_TEST_PROXY_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("proxy test: %v\n%s", err, out)
		}
		return
	}

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.RequestURI != "http://guide.test/epg.xml" {
			t.Errorf("unexpected HTTP proxy request: %s %s", r.Method, r.RequestURI)
		}
		io.WriteString(w, "proxy")
	}))
	defer proxy.Close()
	var connected atomic.Bool
	tunnel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "guide.test:443" {
			t.Errorf("unexpected HTTPS proxy request: %s %s", r.Method, r.Host)
		}
		connected.Store(true)
		// Stop at CONNECT so the test never needs an upstream TLS server.
		w.WriteHeader(http.StatusForbidden)
	}))
	defer tunnel.Close()
	t.Setenv("REQUEST_METHOD", "")
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", tunnel.URL)
	t.Setenv("NO_PROXY", "direct.test")

	client := New(nil, nil).client
	tr := client.Transport.(*http.Transport).Clone()
	direct := errors.New("direct connection")
	// Keep all dials local even if the proxy configuration regresses.
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		switch addr {
		case "direct.test:80":
			return nil, direct
		case proxy.Listener.Addr().String(), tunnel.Listener.Addr().String():
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		default:
			return nil, fmt.Errorf("unexpected address %s", addr)
		}
	}
	client.Transport = tr
	defer client.CloseIdleConnections()
	get := func(url string) error {
		return download(t.Context(), client, url, 128, func(io.Reader) error { return nil })
	}
	if err := get("http://guide.test/epg.xml"); err != nil {
		t.Fatal(err)
	}
	if err := get("https://guide.test/epg.xml"); err == nil || !connected.Load() {
		t.Errorf("HTTPS did not reach the rejecting CONNECT proxy: %v", err)
	}
	if err := get("http://direct.test/epg.xml"); !errors.Is(err, direct) {
		t.Errorf("NO_PROXY did not bypass the proxy: %v", err)
	}
}
