// Test-only TLS terminator for an isolated simulation. It forwards only /pal/
// to one private, fixed panel address and overwrites client headers.
package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

func main() {
	listen := netip.MustParseAddrPort(os.Getenv("TEST_BIND"))
	origin := netip.MustParseAddr(os.Getenv("TEST_SOURCE"))
	dest := netip.MustParseAddrPort(os.Getenv("TEST_BACKEND"))
	if !dest.Addr().IsPrivate() || dest.Port() != 8080 {
		panic("private simulation required")
	}
	target, _ := url.Parse("http://" + dest.String())
	p := httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = listen.String()
		r.Out.Header.Set("X-Forwarded-Proto", "https")
		r.Out.Header.Set("X-Real-IP", origin.String())
	}, FlushInterval: -1, ErrorLog: log.New(io.Discard, "", 0)}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, e := netip.ParseAddrPort(r.RemoteAddr)
		if e != nil || peer.Addr() != origin || r.Host != listen.String() || !strings.HasPrefix(r.URL.Path, "/pal/") || r.Method != "GET" && r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		p.ServeHTTP(w, r)
	})
	srv := http.Server{Addr: listen.String(), Handler: h, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}, ErrorLog: log.New(io.Discard, "", 0), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 150 * time.Second, IdleTimeout: 35 * time.Second}
	go func() { time.Sleep(8 * time.Minute); _ = srv.Close() }()
	if e := srv.ListenAndServeTLS("cert.pem", "key.pem"); e != nil && e != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "gateway unavailable")
		os.Exit(1)
	}
}
