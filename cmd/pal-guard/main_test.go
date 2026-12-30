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
		os.WriteFile(filepath.Join(d, name), make([]byte, 32), 0600)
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
