package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	_ "time/tzdata"

	"golang.org/x/sync/singleflight"
	"palconsole/internal/sim"
	"palconsole/web"
)

const Version = "0.4.0-rc.2"

type obj = map[string]any
type fault struct {
	Status  int
	Message string
}

func (e *fault) Error() string  { return e.Message }
func bad(msg string) error      { return &fault{400, msg} }
func conflict(msg string) error { return &fault{409, msg} }

var forbidden = &fault{403, "此账号无权执行该操作"}
var missing = &fault{404, "找不到记录"}
var needLogin = &fault{401, "请重新登录"}
var needAgain = &fault{428, "请再次验证密码和动态码"}
var dbFault = &fault{503, "账本读写失败，操作已停止"}
var slowed = &fault{429, "操作频繁，请稍后再试"}

func positive(s string, def, cap int) int {
	n, e := strconv.Atoi(s)
	if e != nil || n < 1 {
		return def
	}
	return min(n, cap)
}

type Config struct {
	Dir, Listen, Base, Transport, TLSCert, TLSKey string
	AllowPublicHTTP, AllowAPI, DemoOnly           bool
	Trusted, Clients                              []netip.Prefix
	prefix, host, origin, cookie                  string
	secure                                        bool
}

func env(name, def string) string {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	return v
}
func cidrs(key string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	if os.Getenv(key) == "" {
		return out, nil
	}
	for _, raw := range strings.Split(os.Getenv(key), ",") {
		ip, e := netip.ParsePrefix(strings.TrimSpace(raw))
		if e != nil {
			return nil, fmt.Errorf("%s 必须是 CIDR 列表", key)
		}
		out = append(out, ip.Masked())
	}
	return out, nil
}
func FromEnv() (Config, error) {
	cfg := Config{Dir: env("PANEL_DATA", "/data/panel"), Listen: env("PANEL_LISTEN", "0.0.0.0:8080"), Base: env("PUBLIC_BASE_URL", "http://localhost:18080"), Transport: env("PANEL_TRANSPORT", "http"), TLSCert: os.Getenv("PANEL_TLS_CERT"), TLSKey: os.Getenv("PANEL_TLS_KEY"), AllowPublicHTTP: os.Getenv("ALLOW_PUBLIC_HTTP") == "true", AllowAPI: os.Getenv("ENABLE_READ_API") == "true", DemoOnly: os.Getenv("SIMULATION_ONLY") == "true"}
	var e error
	if cfg.Clients, e = cidrs("CLIENT_CIDRS"); e != nil {
		return cfg, e
	}
	if cfg.Trusted, e = cidrs("TRUSTED_PROXIES"); e != nil {
		return cfg, e
	}
	if e = cfg.validate(); e != nil {
		return cfg, e
	}
	return cfg, nil
}

var prefixPattern = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)*/?$`)

func (c *Config) validate() error {
	u, e := url.Parse(c.Base)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || !prefixPattern.MatchString(u.Path) || strings.ContainsAny(c.Base, "#%\\") {
		return errors.New("PUBLIC_BASE_URL 无效")
	}
	c.prefix = strings.TrimSuffix(u.Path, "/") + "/"
	c.host = strings.ToLower(u.Host)
	if strings.HasSuffix(c.host, ":") {
		return errors.New("外部入口端口不能为空")
	}
	if port := u.Port(); port != "" {
		v, e := strconv.Atoi(port)
		if e != nil || v < 1 || v > 65535 {
			return errors.New("外部入口端口无效")
		}
	}
	if u.Scheme == "https" {
		c.host = strings.TrimSuffix(c.host, ":443")
	} else {
		c.host = strings.TrimSuffix(c.host, ":80")
	}
	c.origin = u.Scheme + "://" + c.host
	c.secure = u.Scheme == "https"
	switch c.Transport {
	case "http":
		if u.Scheme != "http" {
			return errors.New("HTTP 入口应使用 http://")
		}
	case "https":
		if !c.secure || c.TLSCert == "" || c.TLSKey == "" {
			return errors.New("HTTPS 需要证书、私钥和 https://")
		}
	case "proxy":
		if !c.secure || len(c.Trusted) == 0 {
			return errors.New("代理模式需要 https:// 和可信代理来源")
		}
	default:
		return errors.New("不支持的 PANEL_TRANSPORT")
	}
	if !c.secure && !c.AllowPublicHTTP {
		ip, err := netip.ParseAddr(u.Hostname())
		if u.Hostname() != "localhost" && (err != nil || !local(ip)) {
			return errors.New("公网或域名 HTTP 需要明确配置 ALLOW_PUBLIC_HTTP=true")
		}
	}
	c.cookie = "pc_" + digest(c.origin + c.prefix)[:12]
	if c.secure {
		c.cookie = "__Secure-" + c.cookie
	}
	return nil
}
func local(ip netip.Addr) bool { return ip.Unmap().IsLoopback() || ip.Unmap().IsPrivate() }
func contains(ip netip.Addr, ranges []netip.Prefix) bool {
	for _, p := range ranges {
		if p.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}
func (c Config) client(r *http.Request) (netip.Addr, bool) {
	ip, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	addr := ip.Addr().Unmap()
	if c.Transport == "proxy" {
		if !contains(addr, c.Trusted) || r.Header.Get("X-Forwarded-Proto") != "https" {
			return addr, false
		}
		// The last trusted hop must overwrite X-Real-IP.
		addr, err = netip.ParseAddr(r.Header.Get("X-Real-IP"))
		if err != nil {
			return addr, false
		}
	}
	if !c.secure && !c.AllowPublicHTTP && !local(addr) {
		return addr, false
	}
	return addr, len(c.Clients) == 0 || contains(addr, c.Clients)
}

type counter struct {
	since int64
	n     int
}
type limiter struct {
	mu        sync.Mutex
	hits      map[string]counter
	lastSweep int64
}

func (l *limiter) allow(k string, limit int, window int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string]counter{}
	}
	now := unix()
	if len(l.hits) >= 8192 && l.lastSweep < now {
		l.lastSweep = now
		for k, v := range l.hits {
			if now-v.since >= window {
				delete(l.hits, k)
			}
		}
	}
	c, found := l.hits[k]
	if !found && len(l.hits) >= 8192 {
		return false
	}
	if c.since == 0 || now-c.since >= window {
		c = counter{since: now}
	}
	c.n++
	l.hits[k] = c
	return c.n <= limit
}

type App struct {
	*store
	cfg       Config
	mux       *http.ServeMux
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	rate      limiter
	guestRate limiter
	authRate  limiter
	tokenRate limiter
	traffic   limiter
	pageRate  limiter
	readLogMu sync.Mutex
	lastRead  map[string]int64
	slots     chan struct{}
	passwords chan struct{}
	authMu    sync.Mutex
	// Exclusive policy changes and final delivery guards share this barrier.
	policy      sync.RWMutex
	enroll      map[string]setup
	cacheMu     sync.Mutex
	cache       map[string]*snapshot
	demos       map[string]*sim.Server
	sampleGroup singleflight.Group
	workers     sync.Map
	perSite     sync.Map
	busy        sync.Map
}

func New(cfg Config) (*App, error) {
	if e := cfg.validate(); e != nil {
		return nil, e
	}
	s, e := openStore(cfg.Dir)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{store: s, cfg: cfg, ctx: ctx, cancel: cancel, mux: http.NewServeMux(), slots: make(chan struct{}, 4), passwords: make(chan struct{}, 3), enroll: map[string]setup{}, cache: map[string]*snapshot{}, demos: map[string]*sim.Server{}}
	a.routes()
	return a, nil
}
func (a *App) Start() {
	a.wg.Add(1)
	go func() { defer a.wg.Done(); a.loop() }()
}
func (a *App) Close() { a.cancel(); a.wg.Wait(); a.close() }
func (a *App) siteLock(id string) *sync.Mutex {
	m, _ := a.perSite.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if recover() != nil {
			log.Print("request stopped after an internal error")
			failed(w, dbFault)
		}
	}()
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("Cache-Control", "no-store")
	if r.URL.Path == "/healthz" && r.Method == "GET" {
		peer, e := netip.ParseAddrPort(r.RemoteAddr)
		if e != nil || !peer.Addr().IsLoopback() && !strings.HasPrefix(a.cfg.Listen, peer.Addr().String()+":") && !strings.HasPrefix(a.cfg.Listen, "["+peer.Addr().String()+"]:") {
			failed(w, missing)
			return
		}
		if !a.healthy() || a.db.PingContext(r.Context()) != nil {
			failed(w, dbFault)
			return
		}
		respond(w, 200, obj{"status": "ok"})
		return
	}
	host := strings.ToLower(r.Host)
	if a.cfg.secure {
		host = strings.TrimSuffix(host, ":443")
	} else {
		host = strings.TrimSuffix(host, ":80")
	}
	if host != a.cfg.host {
		failed(w, &fault{421, "访问地址与 PUBLIC_BASE_URL 不符"})
		return
	}
	ip, ok := a.cfg.client(r)
	if !ok {
		failed(w, forbidden)
		return
	}
	if r.URL.Path == a.cfg.prefix+"status/" && r.Method == "GET" {
		dest := a.cfg.prefix + "status"
		if r.URL.RawQuery != "" {
			dest += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, dest, 308)
		return
	}
	if r.URL.Path == strings.TrimSuffix(a.cfg.prefix, "/") && r.Method == "GET" {
		http.Redirect(w, r, a.cfg.prefix, 308)
		return
	}
	if !strings.HasPrefix(r.URL.Path, a.cfg.prefix) {
		failed(w, missing)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != a.cfg.origin {
		failed(w, forbidden)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		if !a.healthy() {
			failed(w, dbFault)
			return
		}
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Method != "POST" || r.Header.Get("Origin") != a.cfg.origin || media != "application/json" {
			failed(w, forbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 192<<10)
	}
	r.URL.Path = "/" + strings.TrimPrefix(r.URL.Path, a.cfg.prefix)
	r.URL.RawPath = ""
	key := a.ref("peer", ip.String())
	// Keep anonymous status, static resources, login and user actions in independent pools.
	pool := &a.guestRate
	switch {
	case strings.HasPrefix(r.URL.Path, "/v1/"):
		pool = &a.tokenRate
	case r.URL.Path == "/" || r.URL.Path == "/app/bootstrap" || r.URL.Path == "/app/login" || strings.HasPrefix(r.URL.Path, "/app/setup"):
		pool = &a.pageRate
	case strings.HasPrefix(r.URL.Path, "/app/"):
		if c, e := r.Cookie(a.cfg.cookie); e == nil && len(c.Value) == 43 {
			pool = &a.traffic
		}
	}
	if !pool.allow("all"+key, 900, 60) {
		failed(w, slowed)
		return
	}
	a.mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), peerKey{}, key)))
}

type peerKey struct{}
type request struct {
	*http.Request
	w       http.ResponseWriter
	user    User
	session session
	peer    string
}

func (r *request) read(v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		return bad("请求格式不正确或字段超出范围")
	}
	return nil
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failed(w http.ResponseWriter, err error) {
	var f *fault
	if !errors.As(err, &f) {
		f = dbFault
	}
	respond(w, f.Status, obj{"error": f.Message})
}

type endpoint func(*request) (any, error)

func (a *App) on(pattern, access string, fn endpoint) {
	a.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		q := &request{Request: r, w: w, peer: r.Context().Value(peerKey{}).(string)}
		if access != "open" {
			u, s, e := a.authenticate(r)
			if e != nil {
				failed(w, e)
				return
			}
			q.user, q.session = u, s
			if access == "owner" && u.Role != "owner" {
				failed(w, forbidden)
				return
			}
			if r.Method == "POST" && !equal(r.Header.Get("X-CSRF-Token"), s.CSRF) {
				failed(w, forbidden)
				return
			}
		}
		value, e := fn(q)
		if e != nil {
			failed(w, e)
			return
		}
		if value != nil {
			respond(w, 200, value)
		}
	})
}
func (a *App) routes() {
	a.authRoutes()
	a.serverRoutes()
	a.actionRoutes()
	a.ownerRoutes()
	a.libraryRoutes()
	a.extraRoutes()
	assets := web.Assets()
	files := http.FileServerFS(assets)
	a.mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/status" {
			index, err := fs.ReadFile(assets, "index.html")
			if err != nil {
				failed(w, missing)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(index)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") && !strings.HasSuffix(r.URL.Path, "/") || r.URL.Path == "/logo.svg" {
			files.ServeHTTP(w, r)
			return
		}
		failed(w, missing)
	})
}
