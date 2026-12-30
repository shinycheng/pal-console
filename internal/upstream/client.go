// Package upstream is deliberately limited to typed Pocketpair and PalDefender calls.
package upstream

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const GameRoot = "/v1/api"
const PluginRoot = "/v1/pdapi"
const GameVersion = "1.1.1.106792"
const PluginVersion = "1.10.2"

var pathRe = regexp.MustCompile(`^(/[A-Za-z0-9_~.-]+)*$`)
var hostRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var accountRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9]{1,14}_[A-Za-z0-9][A-Za-z0-9_.:-]{0,110}$`)
var guidRe = regexp.MustCompile(`^[a-f0-9]{32}$`)

func GUID(id string) string {
	s := strings.ToLower(strings.ReplaceAll(id, "-", ""))
	if !guidRe.MatchString(s) || s == strings.Repeat("0", 32) {
		return ""
	}
	return s
}
func ValidAccount(id string) bool {
	return accountRe.MatchString(id) && !strings.Contains(id, "..") && !strings.HasSuffix(id, "_0")
}

// Normalize accepts an optional reverse proxy prefix. No query, target override or dot segment is allowed.
func Normalize(raw, suffix string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	bad := errors.New("请填写完整的 HTTP 或 HTTPS 地址，不含账号、参数或特殊路径")
	if err != nil || len(raw) > 512 || u.User != nil || u.Opaque != "" || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.ForceQuery || u.RawQuery != "" || strings.ContainsAny(raw, "#%\\") || strings.HasSuffix(u.Host, ":") {
		return "", bad
	}
	host := strings.ToLower(u.Hostname())
	if ip, e := netip.ParseAddr(host); e != nil {
		if !hostRe.MatchString(host) || strings.Contains(host, "..") || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasPrefix(host, "metadata.") {
			return "", bad
		}
	} else if !permitted(ip, true) {
		return "", errors.New("不能使用本机回环、未指定地址或元数据地址")
	}
	if port := u.Port(); port != "" {
		p, e := strconv.Atoi(port)
		if e != nil || p < 1 || p > 65535 {
			return "", bad
		}
	}
	path := strings.TrimRight(u.Path, "/")
	if !pathRe.MatchString(path) {
		return "", bad
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "." || seg == ".." {
			return "", bad
		}
	}
	if suffix != "" {
		path = strings.TrimSuffix(path, suffix)
		if strings.Contains(path, GameRoot) || strings.Contains(path, PluginRoot) {
			return "", errors.New("接口前缀错误或重复")
		}
	}
	u.Path = path + suffix
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}
func Origin(raw string) bool {
	u, e := url.Parse(raw)
	return raw == "" || e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && raw == u.Scheme+"://"+u.Host && !strings.ContainsAny(raw, "\n\r\\%")
}
func permitted(ip netip.Addr, private bool) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.Zone() != "" || ip.IsPrivate() && !private {
		return false
	}
	// Link-local is denied above. Block additional cloud metadata, shared and address translation ranges.
	for _, block := range []string{"0.0.0.0/8", "100.64.0.0/10", "168.63.129.16/32", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "fd00:ec2::254/128", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "::/96"} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

var errAddress = errors.New("blocked")

func safeDial(private bool) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, errAddress
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		// Resolve exactly once per connection, then dial by IP. Reject mixed answers.
		if len(ips) == 0 {
			return nil, errAddress
		}
		for _, ip := range ips {
			if !permitted(ip, private) {
				return nil, errAddress
			}
		}
		d := net.Dialer{Timeout: 3 * time.Second}
		for _, ip := range ips {
			var conn net.Conn
			conn, err = d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, err
	}
}

type Credentials struct{ Game, Read, Grant, Mod string }
type Config struct {
	Game, Plugin, Origin string
	Private              bool
	Keys                 Credentials
}
type Client struct {
	config Config
	http   *http.Client
}

func New(cfg Config, transport http.RoundTripper) *Client {
	if transport == nil {
		transport = &http.Transport{DialContext: safeDial(cfg.Private), DisableKeepAlives: true, DisableCompression: true, TLSHandshakeTimeout: 4 * time.Second, MaxResponseHeaderBytes: 32768, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	}
	return &Client{config: cfg, http: &http.Client{Timeout: 8 * time.Second, Transport: transport, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}
}

type Code string

const (
	OK        Code = "ok"
	Off       Code = "disabled"
	Auth      Code = "auth"
	Forbidden Code = "permission"
	Cors      Code = "origin"
	Missing   Code = "missing"
	Invalid   Code = "invalid"
	Changed   Code = "schema"
	Denied    Code = "address"
	Offline   Code = "unreachable"
	Cert      Code = "certificate"
	Timeout   Code = "timeout"
	Failed    Code = "upstream"
	Redirect  Code = "redirect"
	Rejected  Code = "rejected"
	Capacity  Code = "capacity"
)

func (s Code) Text() string {
	return map[Code]string{OK: "已连接", Off: "未配置", Auth: "认证失败", Forbidden: "缺少所需权限或来源受限", Cors: "Origin 不匹配", Missing: "路径错误或无记录", Invalid: "参数不符合上游要求", Changed: "响应格式或数量异常", Denied: "地址受限，请核对私网授权", Offline: "连接失败，请检查端口、容器网络与监听地址", Cert: "证书无效或 TLS 不兼容", Timeout: "等待回执超时", Failed: "上游异常", Redirect: "拒绝跟随重定向", Rejected: "上游拒绝操作", Capacity: "校验失败，可能是容量不足、数量或 ID 无效"}[s]
}

type channel int

const (
	game channel = iota
	read
	grant
	mod
)

func (c *Client) call(ctx context.Context, ch channel, path string, body, out any) Code {
	cfg := c.config
	base, key := cfg.Plugin, cfg.Keys.Read
	switch ch {
	case game:
		base, key = cfg.Game, cfg.Keys.Game
	case grant:
		key = cfg.Keys.Grant
	case mod:
		key = cfg.Keys.Mod
	}
	if base == "" || key == "" {
		return Off
	}
	method := "GET"
	var in io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return Invalid
		}
		in = bytes.NewReader(data)
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, in)
	if err != nil {
		return Invalid
	}
	req.Header.Set("Accept", "application/json")
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
		req.GetBody = nil
	}
	if ch == game {
		req.SetBasicAuth("admin", key)
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
		if cfg.Origin != "" {
			req.Header.Set("Origin", cfg.Origin)
		}
	}
	res, err := c.http.Do(req)
	if err != nil {
		var ne net.Error
		var te *tls.CertificateVerificationError
		switch {
		case errors.Is(err, errAddress):
			return Denied
		case errors.As(err, &ne) && ne.Timeout():
			return Timeout
		case errors.As(err, &te) || strings.Contains(err.Error(), "tls:"):
			return Cert
		default:
			return Offline
		}
	}
	defer res.Body.Close()
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return Failed
	}
	var envelope struct {
		Error   *struct{ Code string }
		Success json.RawMessage
	}
	envelopeErr := json.Unmarshal(data, &envelope)
	ec := ""
	if envelope.Error != nil {
		ec = envelope.Error.Code
	}
	switch {
	case res.StatusCode >= 500:
		return Failed
	case res.StatusCode >= 300 && res.StatusCode < 400:
		return Redirect
	case res.StatusCode == 401:
		return Auth
	case res.StatusCode == 403:
		if bytes.Contains(bytes.ToLower(data), []byte("origin")) || bytes.Contains(bytes.ToLower(data), []byte("cors")) {
			return Cors
		}
		return Forbidden
	case res.StatusCode == 204 && out == nil && body != nil && ch == game && len(data) == 0:
		return OK
	case (res.StatusCode == 404 || res.StatusCode == 409 || res.StatusCode == 422) && ch != game && (ec == "PLAYER_OFFLINE" || ec == "PLAYER_NOT_FOUND" || ec == "VALIDATION_FAILED" || ec == "INVALID_REQUEST" || ec == "PLAYER_NOT_ONLINE"):
		return Rejected
	case res.StatusCode == 404:
		return Missing
	case res.StatusCode == 400:
		switch ec {
		case "VALIDATION_FAILED":
			return Capacity
		case "INVALID_REQUEST", "INVALID_JSON", "INVALID_ARGUMENT":
			return Invalid
		case "PLAYER_NOT_FOUND", "PLAYER_OFFLINE", "NOT_BANNED", "ALREADY_BANNED", "PLAYER_NOT_ONLINE":
			return Rejected
		}
		return Failed
	case res.StatusCode != 200 || envelope.Error != nil:
		return Failed
	// PalDefender 1.10.2 uses different success shapes by endpoint. Some
	// only return counts or an object. A contradictory flag must never be
	// overwritten by matching payload data, even for those endpoints.
	case body != nil && ch != game && (envelopeErr != nil || len(envelope.Success) > 0 && !bytes.Equal(bytes.TrimSpace(envelope.Success), []byte("true"))):
		return Changed
	}
	if out != nil {
		if json.Unmarshal(data, out) != nil {
			return Changed
		}
	} else if s := strings.TrimSpace(string(data)); s != "" && s != "{}" && s != "OK" && s != "true" {
		return Changed
	}
	return OK
}

type Info struct {
	Version string `json:"version"`
	Server  string `json:"servername"`
	World   string `json:"worldguid"`
}
type Metrics struct {
	Online    *int     `json:"currentplayernum"`
	Capacity  *int     `json:"maxplayernum"`
	FPS       *float64 `json:"serverfps"`
	Average   float64  `json:"serverfpsaverage"`
	FrameTime float64  `json:"serverframetime"`
	Days      int      `json:"days"`
	Uptime    int64    `json:"uptime"`
	Camps     int      `json:"basecampnum"`
}
type GamePlayer struct {
	Name, AccountName, PlayerID, UserID string
	Level                               int
	Ping                                float64
}
type Pos struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}
type PluginPlayer struct {
	Name, PlayerUID, UserID, GuildName, GuildUUID, Status string
	MapLocation                                           *Pos
}
type Probe struct {
	Info          Info
	Metrics       Metrics
	Version       string
	GamePlayers   []GamePlayer
	PluginPlayers []PluginPlayer
	PluginOnline  *int
	Codes         map[string]Code
}

func (c *Client) Probe(ctx context.Context) Probe {
	var p Probe
	var games struct{ Players []GamePlayer }
	var pd struct {
		Players []PluginPlayer
		Meta    *struct{ PlayerCount, OnlineCount *int }
	}
	var v struct {
		Version struct {
			Version             string
			Major, Minor, Patch int
			Beta                bool
		}
	}
	type check struct {
		key  string
		ch   channel
		path string
		dest any
	}
	checks := []check{{"info", game, "/info", &p.Info}, {"metrics", game, "/metrics", &p.Metrics}, {"players", game, "/players", &games}, {"version", read, "/version", &v}, {"roster", read, "/players", &pd}}
	type result struct {
		k string
		c Code
	}
	done := make(chan result, len(checks))
	for _, j := range checks {
		go func() { done <- result{j.key, c.call(ctx, j.ch, j.path, nil, j.dest)} }()
	}
	p.Codes = map[string]Code{}
	for range checks {
		r := <-done
		p.Codes[r.k] = r.c
	}
	bad := func(k string) {
		if p.Codes[k] == OK {
			p.Codes[k] = Changed
		}
	}
	p.Info.World = GUID(p.Info.World)
	if p.Info.World == "" || p.Info.Version == "" {
		bad("info")
	}
	if p.Codes["info"] != OK {
		p.Info = Info{}
	}
	m := p.Metrics
	if m.Online == nil || m.Capacity == nil || m.FPS == nil || *m.Capacity < 1 || *m.Online < 0 || *m.FPS < 0 {
		bad("metrics")
	}
	if p.Codes["metrics"] != OK {
		p.Metrics = Metrics{}
	}
	if games.Players == nil {
		bad("players")
	} else if p.Codes["players"] == OK {
		p.GamePlayers = games.Players
	}
	if pd.Players == nil || pd.Meta == nil || pd.Meta.PlayerCount == nil || *pd.Meta.PlayerCount != len(pd.Players) || pd.Meta.OnlineCount == nil || *pd.Meta.OnlineCount < 0 || *pd.Meta.OnlineCount > len(pd.Players) {
		bad("roster")
	} else if p.Codes["roster"] == OK {
		p.PluginPlayers = pd.Players
		p.PluginOnline = pd.Meta.OnlineCount
	}
	ver := v.Version
	if ver.Version == "" || strings.TrimPrefix(ver.Version, "v") != fmt.Sprintf("%d.%d.%d", ver.Major, ver.Minor, ver.Patch) {
		bad("version")
	}
	if p.Codes["version"] == OK {
		p.Version = strings.TrimPrefix(ver.Version, "v")
		if ver.Beta {
			p.Version += "-beta"
		}
	}
	return p
}
func (p Probe) GameSupported() bool {
	return p.Codes["info"] == OK && strings.TrimPrefix(p.Info.Version, "v") == GameVersion
}
func (p Probe) PluginSupported() bool { return p.Codes["version"] == OK && p.Version == PluginVersion }
