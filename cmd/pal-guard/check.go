// Optional Linux supervisor for existing Palworld installations. It has no
// Docker socket and can start/stop only the child process it created.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	pal       = "/pal/Package"
	gameBin   = pal + "/Pal/Binaries/Linux"
	saved     = pal + "/Pal/Saved"
	configDir = saved + "/Config/LinuxServer"
	pluginDir = gameBin + "/PalDefender"
	gameExe   = gameBin + "/PalServer-Linux-Shipping"
	ready     = "ready"
	noWorld   = "world-unloaded"
	mismatch  = "world-mismatch"
	uncertain = "incomplete"
	stalled   = "save-stalled"
	missing   = "save-missing"
)

var rxID = regexp.MustCompile("^[0-9A-Fa-f]{32}$")
var worldRx = regexp.MustCompile(`(?im)^[ \t]*DedicatedServerName[ \t]*=[ \t]*"?([0-9a-f]{32})"?[ \t]*\r?$`)

type instance struct {
	world, dir, api, admin, mod string
	client                      *http.Client
	rconPort                    int
}

func readInstance() (*instance, error) {
	b, e := os.ReadFile(configDir + "/GameUserSettings.ini")
	if e != nil {
		return nil, e
	}
	id := worldRx.FindAllSubmatch(bytes.TrimPrefix(b, []byte("\uFEFF")), -1)
	if len(id) != 1 || strings.Trim(string(id[0][1]), "0") == "" {
		return nil, errors.New("expected one existing world")
	}
	dir := saved + "/SaveGames/0/" + string(id[0][1])
	if f, err := os.Lstat(dir); err != nil || !f.IsDir() {
		return nil, errors.New("original world directory missing")
	}
	b, e = os.ReadFile(configDir + "/PalWorldSettings.ini")
	if e != nil {
		return nil, e
	}
	admin, port, rp, e := gameSettings(b, os.Getenv("PAL_REQUIRE_JOIN_PASSWORD") == "true")
	if e != nil {
		return nil, e
	}
	x := &instance{world: strings.ToLower(string(id[0][1])), dir: dir, admin: admin, api: fmt.Sprintf("http://127.0.0.1:%d/v1/api/", port), rconPort: rp}
	x.client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16384}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if pin := os.Getenv("PALDEFENDER_SHA256"); pin != "" {
		x.mod = gameBin + "/PalDefender.so"
		lib, e := os.Open(x.mod)
		if e != nil {
			return nil, e
		}
		defer lib.Close()
		h := sha256.New()
		if _, e = io.Copy(h, lib); e != nil || hex.EncodeToString(h.Sum(nil)) != strings.ToLower(pin) {
			return nil, errors.New("PalDefender digest mismatch")
		}
	}
	if !x.inspect(time.Now()).Present {
		return nil, errors.New("original world file missing or empty")
	}
	return x, nil
}
func prepare() error {
	if os.Geteuid() == 0 {
		return errors.New("run as game user")
	}
	if e := os.Chdir(pal); e != nil {
		return e
	}
	f, e := os.Stat(gameExe)
	if e != nil {
		return e
	}
	if f.Mode()&0100 == 0 {
		if err := os.Chmod(gameExe, f.Mode().Perm()|0100); err != nil {
			return err
		}
	}
	return ensureSteam(pal+"/linux64/steamclient.so", gameBin+"/steamclient.so")
}

// Never expose a partial library. A missing path, a dangling link and an
// empty file can be repaired without writing through a symbolic link.
func ensureSteam(source, target string) error {
	st, err := os.Lstat(target)
	if err == nil && st.Mode()&os.ModeSymlink != 0 {
		// A broken or cyclic link can be replaced as a directory entry. Do
		// not write to its target, even if the target is inaccessible.
		st, err = os.Stat(target)
		if errors.Is(err, syscall.ELOOP) || os.IsPermission(err) {
			err = os.ErrNotExist
		}
	}
	if err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("invalid steam library destination")
		}
		if st.Size() > 0 {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("invalid steam library source")
	}
	dst, err := os.CreateTemp(filepath.Dir(target), ".steamclient-*")
	if err != nil {
		return err
	}
	defer os.Remove(dst.Name())
	n, err := io.Copy(dst, src)
	if err == nil && n != info.Size() {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		err = dst.Chmod(0700)
	}
	if err == nil {
		err = dst.Sync()
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(dst.Name(), target)
}

type diskState struct {
	Present      bool
	Age          int64
	ActiveWriter bool
	RecentChange bool
	Level, Meta  int64
	TempAge      int64
}

// A save or an ordinary stop requires a verified pair and no pending files.
func (d diskState) idle() bool {
	return d.Present && !d.ActiveWriter && d.TempAge < 0
}

// The game sometimes leaves world_save_bak after an unloaded world. Only
// this recovery path may tolerate an old backup marker, never a pending write.
func (d diskState) canRecover() bool {
	return d.Present && !d.ActiveWriter && !d.RecentChange && d.Age >= 90 && (d.TempAge < 0 || d.TempAge >= 90)
}

func (x *instance) inspect(now time.Time) diskState {
	st := diskState{Present: true, TempAge: -1}
	for _, v := range []struct {
		n string
		t *int64
	}{{"Level.sav", &st.Level}, {"LevelMeta.sav", &st.Meta}} {
		f, e := os.Lstat(filepath.Join(x.dir, v.n))
		if e != nil || !f.Mode().IsRegular() || f.Size() < 13 {
			st.Present = false
			continue
		}
		*v.t = f.ModTime().UnixNano()
		age := max(int64(0), int64(now.Sub(f.ModTime())/time.Second))
		st.Age = max(st.Age, age)
		st.RecentChange = st.RecentChange || age < 90
	}
	for _, n := range []string{"world_save_bak", "world_save_temp", "Level.sav.new_tmp", "LevelMeta.sav.new_tmp"} {
		fi, e := os.Lstat(filepath.Join(x.dir, n))
		if e != nil {
			if !os.IsNotExist(e) {
				st.ActiveWriter = true
				st.Present = false
			}
			continue
		}
		age := max(int64(0), int64(now.Sub(fi.ModTime())/time.Second))
		// Compare unrounded times. A marker can precede both committed files
		// by milliseconds. Never delete game-owned paths or trust future dates.
		if n == "world_save_bak" && fi.IsDir() && st.Present && fi.ModTime().UnixNano() < min(st.Level, st.Meta) &&
			max(st.Level, st.Meta) <= now.Add(-2*time.Second).UnixNano() {
			continue
		}
		if st.TempAge < 0 || age < st.TempAge {
			st.TempAge = age
		}
		if age < 90 || n != "world_save_bak" || !fi.IsDir() {
			st.ActiveWriter = true
		}
	}
	return st
}

func (x *instance) request(ctx context.Context, path string, out any) bool {
	var r *http.Request
	var e error
	switch path {
	case "info", "metrics", "players":
		r, e = http.NewRequestWithContext(ctx, "GET", x.api+path, nil)
	case "save", "shutdown":
		body := []byte("{}")
		if path == "shutdown" {
			body = []byte(`{"waittime":2,"message":"Server stopping"}`)
		}
		r, e = http.NewRequestWithContext(ctx, "POST", x.api+path, bytes.NewReader(body))
		if e == nil {
			r.Header.Set("Content-Type", "application/json")
			r.GetBody = nil
		}
	default:
		return false
	}
	if e != nil {
		return false
	}
	r.SetBasicAuth("admin", x.admin)
	r.Header.Set("Accept", "application/json")
	res, e := x.client.Do(r)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && !(out == nil && res.StatusCode == 204) {
		return false
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 1024*1024))
	if e != nil {
		return false
	}
	if out == nil {
		return true
	}
	return json.Unmarshal(b, out) == nil
}

type Info struct {
	World   string `json:"worldguid"`
	Version string `json:"version"`
}
type Metrics struct {
	FPS    *float64 `json:"serverfps"`
	Count  *int     `json:"currentplayernum"`
	Max    int      `json:"maxplayernum"`
	Uptime *int64   `json:"uptime"`
}
type sample struct {
	State   string  `json:"state"`
	At      int64   `json:"at"`
	Online  int     `json:"online"`
	FPS     float64 `json:"fps"`
	Age     int64   `json:"age"`
	TempAge int64   `json:"tempAge"`
	Usable  bool    `json:"usable"`
}

func classify(expected string, i Info, m Metrics, players int, ok bool, d diskState) sample {
	out := sample{At: time.Now().Unix(), Online: players, Age: d.Age, TempAge: d.TempAge, State: uncertain}
	if !ok || i.Version == "" || m.Max < 1 || m.Uptime == nil || *m.Uptime < 0 || players < 0 {
		return out
	}
	id := strings.ToLower(strings.ReplaceAll(i.World, "-", ""))
	switch {
	case (id == "" || id == strings.Repeat("0", 32)) && (m.Count == nil || *m.Count == 0) && (m.FPS == nil || *m.FPS == 0) && players == 0:
		out.State = noWorld
	case !rxID.MatchString(id) || id != expected:
		out.State = mismatch
	case !d.Present:
		out.State = missing
	case m.Count != nil && m.FPS != nil && *m.FPS > 0 && *m.Count == players && players <= m.Max:
		out.Usable = true
		out.FPS = *m.FPS
		out.State = ready
		if d.Age > 150 || d.TempAge >= 90 {
			out.State = stalled
		}
	}
	return out
}
func (x *instance) probe(parent context.Context) sample {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	var i Info
	var m Metrics
	var p struct {
		Players []json.RawMessage `json:"players"`
	}
	ok := x.request(ctx, "info", &i) && x.request(ctx, "metrics", &m) && x.request(ctx, "players", &p) && p.Players != nil
	n := -1
	if ok {
		n = len(p.Players)
	}
	return classify(x.world, i, m, n, ok, x.inspect(time.Now()))
}
func (x *instance) validBeforeWrite(ctx context.Context, requireEmpty bool) (diskState, bool) {
	maxAttempts := 30
	if requireEmpty {
		maxAttempts = 3
	}
	for j := 0; j < maxAttempts; j++ {
		s := x.probe(ctx)
		d := x.inspect(time.Now())
		if s.Usable && d.idle() && (!requireEmpty || s.Online == 0 && d.Age > 150) {
			return d, true
		}
		if s.State == noWorld || s.State == mismatch || s.State == missing || ctx.Err() != nil {
			break
		}
		if !wait(ctx, time.Second) {
			break
		}
	}
	return diskState{}, false
}
func wait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
