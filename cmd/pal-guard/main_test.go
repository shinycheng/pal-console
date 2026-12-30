package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func fakeProbe() (Info, Metrics, diskState) {
	count, fps, up := 0, 59.0, int64(88)
	return Info{"0123456789abcdef0123456789abcdef", "ok"}, Metrics{&fps, &count, 32, &up}, diskState{Present: true, TempAge: -1, Age: 14}
}
func TestDetection(t *testing.T) {
	i, m, d := fakeProbe()
	u := int64(10)
	for _, c := range []struct {
		want    string
		info    Info
		metrics Metrics
		n       int
		up      bool
		disk    diskState
	}{
		{ready, i, m, 0, true, d}, {uncertain, i, m, 1, true, d}, {uncertain, i, m, 0, false, d},
		{mismatch, Info{"different", "v1"}, m, 0, true, d}, {uncertain, Info{}, Metrics{}, 0, true, d},
		{noWorld, Info{"", "v1"}, Metrics{Max: 32, Uptime: &u}, 0, true, d},
		{mismatch, Info{"", "v1"}, Metrics{Max: 32, Uptime: &u}, 1, true, d},
		{stalled, i, m, 0, true, diskState{Present: true, TempAge: -1, Age: 160}},
		{missing, i, m, 0, true, diskState{}},
	} {
		s := classify(i.World, c.info, c.metrics, c.n, c.up, c.disk)
		if s.State != c.want {
			t.Errorf("%+v => %s", c, s.State)
		}
	}
}
func TestRecoveryPolicy(t *testing.T) {
	i, m, d := fakeProbe()
	p := policy{}
	present := classify(i.World, i, m, 0, true, d)
	out := sample{State: noWorld}
	if p.decide(present, time.Minute, d) != "" {
		t.Fatal()
	}
	d.Age = 180
	for _, state := range []string{uncertain, mismatch, missing} {
		for j := 0; j < 8; j++ {
			if p.decide(sample{State: state}, time.Hour, d) != "" {
				t.Fatal(state)
			}
		}
	}
	for j := 0; j < 2; j++ {
		if p.decide(out, time.Hour, d) != "" {
			t.Fatal("early")
		}
	}
	if p.decide(out, time.Hour, d) != "recover" {
		t.Fatal("did not recover")
	}
	for _, test := range []struct {
		age        time.Duration
		seen, busy bool
		n          int
		diskage    int64
	}{{time.Minute, true, false, 0, 200}, {time.Hour, false, false, 0, 200}, {time.Hour, true, true, 0, 200}, {time.Hour, true, false, 1, 200}, {time.Hour, true, false, 0, 2}} {
		p = policy{seen: test.seen}
		d.ActiveWriter = test.busy
		d.Age = test.diskage
		out.Online = test.n
		for j := 0; j < 5; j++ {
			if p.decide(out, test.age, d) != "" {
				t.Fatal(test)
			}
		}
	}
	p = policy{}
	present.State = stalled
	d.Age = 240
	var got int
	for j := 0; j < 14; j++ {
		if p.decide(present, time.Hour, d) == "resync" {
			got++
		}
	}
	if got != 1 {
		t.Fatal(got)
	}
	s := supervisor{}
	now := time.Now()
	if !s.reserve(now) || !s.reserve(now.Add(time.Minute)) || s.reserve(now.Add(2*time.Minute)) || !s.reserve(now.Add(32*time.Minute)) {
		t.Fatal("restart cap")
	}
}
func TestExpiredHealthAndKernelPort(t *testing.T) {
	s := status{sample: sample{State: ready, Usable: true, At: time.Now().Unix()}, PID: 1}
	if !fresh(s, time.Now()) || fresh(s, time.Now().Add(2*time.Minute)) {
		t.Fatal("staleness")
	}
	if !containsPort("20: 00000000:2013 00000000:0000 07", 8211) || containsPort("20: 00000000:2013 00000000:0000 07", 8212) {
		t.Fatal("udp")
	}
}
func TestWorldGoneNeverPosts(t *testing.T) {
	var posts atomic.Int32
	dir := t.TempDir()
	for _, f := range []string{"Level.sav", "LevelMeta.sav"} {
		if err := os.WriteFile(filepath.Join(dir, f), make([]byte, 30), 0600); err != nil {
			t.Fatal(err)
		}
	}
	i, m, _ := fakeProbe()
	var live atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			posts.Add(1)
			if r.URL.Path != "/save" {
				t.Error("unexpected write")
			}
			w.WriteHeader(200)
			return
		}
		data := map[string]any{"info": map[string]string{"version": "v1"}, "players": map[string]any{"players": []int{}}, "metrics": map[string]int{"maxplayernum": 32, "uptime": 900}}
		if live.Load() {
			data["info"] = i
			data["metrics"] = m
		}
		json.NewEncoder(w).Encode(data[r.URL.Path[1:]])
	}))
	defer srv.Close()
	x := &instance{api: srv.URL + "/", client: srv.Client(), dir: dir, world: i.World}
	d, ok := x.validBeforeWrite(context.Background(), false)
	if ok || posts.Load() != 0 || d.Present {
		t.Fatal("do not save unloaded world")
	}
	live.Store(true)
	_, ok = x.validBeforeWrite(context.Background(), false)
	if !ok || posts.Load() != 0 {
		t.Fatal("healthy empty world")
	}
	if !x.request(context.Background(), "save", nil) || posts.Load() != 1 {
		t.Fatal("stable save")
	}
}

func TestExclusiveWorldAndStaleMarker(t *testing.T) {
	d := t.TempDir()
	lock, err := exclusive(d)
	if err != nil {
		t.Fatal(err)
	}
	if f, err := exclusive(d); err == nil {
		f.Close()
		t.Fatal("second process acquired lock")
	}
	lock.Close()
	f, err := exclusive(d)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	now := time.Now()
	x := &instance{dir: d}
	marker := filepath.Join(d, "world_save_bak")
	os.Mkdir(marker, 0700)
	for _, name := range []string{"Level.sav", "LevelMeta.sav"} {
		path := filepath.Join(d, name)
		if err := os.WriteFile(path, make([]byte, 32), 0600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-5 * time.Second)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if !x.inspect(now).ActiveWriter {
		t.Fatal("recent marker ignored")
	}
	old := now.Add(-time.Minute * 4)
	os.Chtimes(marker, old, old)
	if v := x.inspect(now); v.ActiveWriter || v.TempAge >= 0 {
		t.Fatal("old directory predates complete save", v)
	}
	untouched := old.Add(-time.Hour)
	os.Chtimes(filepath.Join(d, "Level.sav"), untouched, untouched)
	if v := x.inspect(now); v.TempAge < 90 {
		t.Fatal("incomplete save must remain suspect", v)
	}
	if _, e := os.Stat(marker); e != nil {
		t.Fatal("must never remove previous directory")
	}
}
func TestNoWorldZeroFieldsAndBusyPlayers(t *testing.T) {
	i, m, d := fakeProbe()
	zero := 0.0
	m.FPS = &zero
	i.World = ""
	if classify("", i, m, 0, true, d).State != noWorld {
		t.Fatal("empty game and zeroed data")
	}
	if classify("", i, m, 1, true, d).State == noWorld {
		t.Fatal("players may be online")
	}
	if classify("", i, m, 0, false, d).State != uncertain {
		t.Fatal("failed probe")
	}
}

func TestGameOptionsReadOnlyActiveRecord(t *testing.T) {
	const header = "[/Script/Pal.PalGameWorldSettings]\n"
	const good = `OptionSettings=(AdminPassword="demo,(valid)",ServerPassword="join",RESTAPIEnabled=TRUE,RESTAPIPort=8213,RCONEnabled=True,RCONPort=25576)`
	const commented = "; " + good + "\n# " + good + "\n// " + good + "\n"
	for _, prefix := range []string{header, header + commented, "\uFEFF[/unrelated]\n" + good + "\n[/Script/Pal.PalGameWorldSettings]\r\n"} {
		admin, port, rcon, err := gameSettings([]byte(prefix+good+" ; ignored"), true)
		if err != nil || admin != "demo,(valid)" || port != 8213 || rcon != 25576 {
			t.Fatal("active settings were not detected", err)
		}
	}
	for _, body := range []string{
		commented,
		good + "\n" + good, "[/other]\n" + good,
		`OptionSettings=(AdminPassword="demo",ServerPassword="",RESTAPIEnabled=True)`,
		`OptionSettings=(AdminPassword="",ServerPassword="demo",RESTAPIEnabled=True)`,
		`OptionSettings=(AdminPassword="demo",ServerPassword="demo",RESTAPIEnabled=False)`,
		`OptionSettings=(AdminPassword="demo",ServerPassword="demo",ServerDescription="x,RESTAPIEnabled=True")`,
		`OptionSettings=(AdminPassword="demo",RESTAPIEnabled=True,Others=(ServerPassword="nested"))`,
		`OptionSettings=(AdminPassword="demo",ServerPassword="x",ServerPassword="",RESTAPIEnabled=True)`,
	} {
		if _, _, _, err := gameSettings([]byte(header+commented+body), true); err == nil {
			t.Error("accepted incomplete or ambiguous private settings")
		}
	}
	for _, bad := range []string{good, ";" + header + good, "#" + header + good, header + `OptionSettings=(AdminPassword="a""b",RESTAPIEnabled=True)`} {
		if _, _, _, err := gameSettings([]byte(bad), false); err == nil {
			t.Fatal("malformed or missing active section")
		}
	}
	escaped := header + `OptionSettings=(AdminPassword="a\"b\\c",ServerPassword="join",RESTAPIEnabled=True,RCONEnabled=False,RCONPort=0)`
	if pw, _, rp, err := gameSettings([]byte(escaped), true); err != nil || pw != `a"b\c` || rp != 0 {
		t.Fatal("escaped credentials or disabled RCON", err)
	}
	const minimal = header + `OptionSettings=(AdminPassword="demo",RESTAPIEnabled=True`
	_, port, rcon, err := gameSettings([]byte(minimal+")"), false)
	if err != nil || port != 8212 || rcon != 0 {
		t.Fatal(port, rcon, err)
	}
	for _, key := range []string{"RESTAPIPort", "RCONPort"} {
		for _, value := range []string{"", "0", "-80", "65536", "182122", "000001", "8212.3", "82oops"} {
			if _, _, _, err := gameSettings([]byte(minimal+",RCONEnabled=True,"+key+"="+value+")"), false); err == nil {
				t.Error("invalid port accepted", key, value)
			}
		}
	}
}

func TestInstallSteamLibrary(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "target")
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(src, "complete")
	for _, kind := range []string{"missing", "empty", "broken-link", "cycle", "existing"} {
		if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		want := "complete"
		switch kind {
		case "empty":
			write(dst, "")
		case "cycle":
			if err := os.Symlink(dst, dst); err != nil {
				t.Fatal(err)
			}
		case "broken-link":
			if err := os.Symlink(filepath.Join(dir, "missing"), dst); err != nil {
				t.Fatal(err)
			}
		case "existing":
			write(dst, "existing")
			want = "existing"
		}
		if err := ensureSteam(src, dst); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(dst); err != nil || string(b) != want {
			t.Fatal(kind, err)
		}
	}
	write(src, "")
	write(dst, "")
	if ensureSteam(src, dst) == nil {
		t.Fatal("empty source used")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal("unexpected temporary file or link target", err)
	}
}

func TestSlowCommitAndClockSkew(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	x := &instance{dir: t.TempDir()}
	write := func(name string, at time.Time) {
		t.Helper()
		path := filepath.Join(x.dir, name)
		if err := os.WriteFile(path, make([]byte, 32), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	commit := now.Add(-151 * time.Second)
	write("Level.sav", commit)
	write("LevelMeta.sav", commit)
	write("Level.sav.new_tmp", now.Add(-120*time.Second))
	if d := x.inspect(now); !d.ActiveWriter || d.TempAge != 120 || d.idle() || d.canRecover() {
		t.Fatal("pending after 90s", d)
	}
	write("Level.sav.new_tmp", now.Add(time.Minute))
	if d := x.inspect(now); d.TempAge != 0 || d.idle() {
		t.Fatal("clock skew used absent marker", d)
	}
	write("Level.sav.new_tmp", commit)
	if d := x.inspect(now); d.idle() {
		t.Fatal("equal time does not prove commit", d)
	}
	write("Level.sav.new_tmp", commit.Add(-100*time.Millisecond))
	if d := x.inspect(now); d.idle() || d.canRecover() {
		t.Fatal("a pending .new_tmp is not a backup", d)
	}
	if err := os.Remove(filepath.Join(x.dir, "Level.sav.new_tmp")); err != nil {
		t.Fatal(err)
	}
	bak := filepath.Join(x.dir, "world_save_bak")
	if err := os.Mkdir(bak, 0700); err != nil {
		t.Fatal(err)
	}
	previous := commit.Add(-100 * time.Millisecond)
	if err := os.Chtimes(bak, previous, previous); err != nil {
		t.Fatal(err)
	}
	if d := x.inspect(commit.Add(4 * time.Second)); !d.idle() {
		t.Fatal("older backup blocked both newer files", d)
	}
	write("LevelMeta.sav", now.Add(-time.Second))
	if d := x.inspect(now); d.canRecover() {
		t.Fatal("one file updated recently", d)
	}
}

func TestStaleBackupOnlyInExplicitRecovery(t *testing.T) {
	x := &instance{dir: t.TempDir()}
	now := time.Now()
	for _, name := range []string{"Level.sav", "LevelMeta.sav"} {
		if err := os.WriteFile(filepath.Join(x.dir, name), make([]byte, 32), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(x.dir, "world_save_bak"), 0700); err != nil {
		t.Fatal(err)
	}
	if d := x.inspect(now.Add(3 * time.Minute)); d.idle() || !d.canRecover() {
		t.Fatal("unloaded backup classification", d)
	}
	if err := os.Mkdir(filepath.Join(x.dir, "world_save_temp"), 0700); err != nil {
		t.Fatal(err)
	}
	if d := x.inspect(now.Add(3 * time.Minute)); d.idle() || d.canRecover() {
		t.Fatal("possible writer with backup", d)
	}
}
func TestGuardUDPPort(t *testing.T) {
	t.Setenv("PAL_GUARD_UDP", "8211")
	if port, err := gamePort("-port=8215", "-publicport=18080"); err != nil || port != 8215 {
		t.Fatal(port, err)
	}
	if port, err := gamePort("-publicport=18080"); err != nil || port != 8211 {
		t.Fatal(port, err)
	}
	if _, err := gamePort("-port=8211", "-port=8215"); err == nil {
		t.Fatal("ambiguous ports")
	}
	for _, v := range []string{"0", "-1", "1x", "8211/udp", "65536", "000001"} {
		t.Setenv("PAL_GUARD_UDP", v)
		if _, err := gamePort(); err == nil {
			t.Fatal(v)
		}
	}
	for v, want := range map[string]int{"": 8211, "65535": 65535, "18081": 18081} {
		t.Setenv("PAL_GUARD_UDP", v)
		if p, err := gamePort(); err != nil || p != want {
			t.Fatal(v, p, err)
		}
	}
}
func TestNoAdditionalSaveDuringPendingCommit(t *testing.T) {
	p := policy{seen: true}
	s := sample{State: stalled, Usable: true}
	d := diskState{Present: true, Age: 210, TempAge: 100, ActiveWriter: true}
	for n := 0; n < 6; n++ {
		if p.decide(s, time.Hour, d) != "" {
			t.Fatal("write with pending files")
		}
	}
	d.TempAge = -1
	d.ActiveWriter = false
	if p.decide(s, time.Hour, d) != "resync" {
		t.Fatal("expected one resync")
	}
	d.TempAge = 120
	d.ActiveWriter = true
	for n := 0; n < 6; n++ {
		if p.decide(s, time.Hour, d) != "" {
			t.Fatal("duplicated a slow write")
		}
	}
	d.TempAge = -1
	d.ActiveWriter = false
	if p.decide(s, time.Hour, d) != "" {
		t.Fatal("replayed after unverified save")
	}
}
