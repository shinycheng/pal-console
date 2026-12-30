package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

const statusFile = "/tmp/pal-guard-status.json"
const period = 30 * time.Second
const maxRestart = 2
const recoveryWindow = 30 * time.Minute

type incident struct {
	At      int64  `json:"at"`
	Event   string `json:"event"`
	State   string `json:"state"`
	SaveAge int64  `json:"age"`
}
type status struct {
	sample
	PID      int        `json:"pid"`
	Misses   int        `json:"misses"`
	Restarts int        `json:"restarts"`
	Started  int64      `json:"started"`
	History  []incident `json:"history"`
}
type supervisor struct {
	x        *instance
	mu       sync.RWMutex
	st       status
	attempts []time.Time
}

func (g *supervisor) snapshot() status {
	g.mu.RLock()
	defer g.mu.RUnlock()
	s := g.st
	s.History = append([]incident(nil), s.History...)
	return s
}
func (g *supervisor) record(event string, s sample) {
	g.mu.Lock()
	if s.State != "" {
		g.st.sample = s
	}
	if event != "" {
		g.st.History = append(g.st.History, incident{time.Now().Unix(), event, g.st.State, g.st.Age})
		if len(g.st.History) > 96 {
			g.st.History = g.st.History[len(g.st.History)-96:]
		}
		log.Printf("guard event=%s state=%s online=%d fps=%.1f age=%ds temporary=%ds consecutive=%d restarts=%d", event, g.st.State, g.st.Online, g.st.FPS, g.st.Age, g.st.TempAge, g.st.Misses, g.st.Restarts)
	}
	b, _ := json.Marshal(g.st)
	g.mu.Unlock()
	f, e := os.CreateTemp("/tmp", "pal-guard-")
	if e != nil {
		log.Print("guard: status file unavailable")
		return
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	e2 := f.Close()
	if e != nil || e2 != nil || os.Rename(f.Name(), statusFile) != nil {
		log.Print("guard: status update failed")
	}
}
func fresh(s status, now time.Time) bool {
	return s.State == ready && s.Usable && s.PID > 0 && s.At > 0 && now.Unix()-s.At >= -3 && now.Unix()-s.At < 70 && s.Age <= 150
}
func health() bool {
	var s status
	b, e := os.ReadFile(statusFile)
	if e != nil || json.Unmarshal(b, &s) != nil || !fresh(s, time.Now()) || syscall.Kill(s.PID, 0) != nil {
		return false
	}
	return udpBound()
}
func udpBound() bool {
	for _, file := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		b, _ := os.ReadFile(file)
		port := os.Getenv("PAL_GUARD_UDP")
		if port == "" {
			port = "8211"
		}
		var p int
		if _, e := fmt.Sscan(port, &p); e != nil || p < 1 || p > 65535 {
			return false
		}
		if containsPort(string(b), p) {
			return true
		}
	}
	return false
}
func (g *supervisor) reserve(now time.Time) bool {
	var recent []time.Time
	for _, t := range g.attempts {
		if now.Sub(t) < recoveryWindow {
			recent = append(recent, t)
		}
	}
	g.attempts = recent
	if len(recent) >= maxRestart {
		return false
	}
	g.attempts = append(recent, now)
	return true
}

type policy struct {
	last      string
	count     int
	seen      bool
	requested bool
}

func (p *policy) decide(s sample, age time.Duration, d diskState) string {
	if p.last != s.State {
		p.last = s.State
		p.count = 0
	}
	if s.Usable {
		p.seen = true
	}
	if s.State == ready {
		p.count = 0
		p.requested = false
		return ""
	}
	if age < 120*time.Second {
		p.count = 0
		return ""
	}
	p.count++
	if p.count < 3 || !d.Present || d.ActiveWriter || s.Online != 0 || !p.seen {
		return ""
	}
	switch s.State {
	case noWorld:
		if d.Age >= 90 {
			return "recover"
		}
	case stalled:
		if d.TempAge < 0 && !p.requested && s.Usable {
			p.requested = true
			return "resync"
		}
	}
	return ""
}

func (g *supervisor) trySave(parent context.Context, empty bool) bool {
	limit := 110 * time.Second
	if empty {
		limit = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	before, ok := g.x.validBeforeWrite(ctx, empty)
	if !ok {
		g.record("skip-save-unverified", sample{})
		return false
	}
	postCtx, finish := context.WithTimeout(ctx, 30*time.Second)
	accepted := g.x.request(postCtx, "save", nil)
	finish()
	if !accepted {
		g.record("save-not-confirmed", sample{})
	}
	for ctx.Err() == nil {
		d := g.x.inspect(time.Now())
		if d.Present && d.Level > before.Level && d.Meta > before.Meta && d.TempAge < 0 {
			g.record("save-files-updated", sample{})
			return true
		}
		if !wait(ctx, 300*time.Millisecond) {
			break
		}
	}
	g.record("save-commit-unverified", sample{})
	return false
}

type game struct {
	cmd   *exec.Cmd
	ended chan struct{}
	code  int
}

func (p *game) done() bool {
	select {
	case <-p.ended:
		return true
	default:
		return false
	}
}
func (p *game) await(d time.Duration) bool {
	select {
	case <-p.ended:
		return true
	case <-time.After(d):
		return false
	}
}
func (g *supervisor) launch(args []string) (*game, error) {
	x, e := readInstance()
	if e != nil {
		return nil, e
	}
	if x.world != g.x.world || x.mod != g.x.mod || x.api != g.x.api || x.admin != g.x.admin || x.rconPort != g.x.rconPort {
		return nil, errors.New("refusing to launch a changed world or plugin")
	}
	if udpBound() {
		return nil, errors.New("game UDP port is already in use")
	}
	cmd := exec.Command(gameExe, append([]string{"Pal"}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	if x.mod != "" {
		cmd.Env = append(cmd.Env, "LD_PRELOAD="+x.mod)
	}
	p := &game{cmd: cmd, ended: make(chan struct{})}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	go func() { _ = cmd.Wait(); p.code = cmd.ProcessState.ExitCode(); close(p.ended) }()
	g.mu.Lock()
	g.st.PID = cmd.Process.Pid
	g.st.Misses = 0
	g.st.Started = time.Now().Unix()
	g.mu.Unlock()
	g.record("process-start", sample{State: "starting", At: time.Now().Unix(), Online: -1})
	return p, nil
}
func (g *supervisor) stop(p *game, recovering bool) {
	if p.done() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 160*time.Second)
	defer cancel()
	if !recovering {
		g.record("requested-stop", sample{State: "stopping", At: time.Now().Unix(), Online: -1})
		if g.trySave(ctx, false) && !p.done() {
			if _, ok := g.x.validBeforeWrite(ctx, false); ok {
				if g.x.request(ctx, "shutdown", nil) {
					g.record("shutdown-accepted", sample{})
					if p.await(24 * time.Second) {
						return
					}
				}
			}
		}
	} else {
		g.record("world-unloaded-no-save", sample{})
	}
	if p.done() {
		return
	}
	// A manual stop must not cut across an in-progress commit, even if one
	// request timed out. The outer container grace period is 240 seconds.
	if !recovering {
		for n := 0; !p.done(); n++ {
			d := g.x.inspect(time.Now())
			if !d.ActiveWriter {
				if p.await(1200 * time.Millisecond) {
					return
				}
				again := g.x.inspect(time.Now())
				if !again.ActiveWriter && d.Level == again.Level && d.Meta == again.Meta {
					break
				}
			}
			if n%15 == 0 {
				g.record("waiting-for-save", sample{})
			}
			if p.await(time.Second) {
				return
			}
		}
	}
	if p.done() {
		return
	}
	g.record("signal-stop", sample{})
	// Never issue save or shutdown to an unloaded world. Signal only our own child.
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	if !p.await(18*time.Second) && recovering {
		// Do not force kill a live world after ambiguous failures.
		g.record("child-still-running", sample{})
	}
}
func (g *supervisor) run(ctx context.Context, args []string) {
	for ctx.Err() == nil {
		p, e := g.launch(args)
		if e != nil {
			g.record("launch-blocked", sample{State: "blocked", Online: -1})
			log.Printf("guard: launch blocked: %v", e)
			<-ctx.Done()
			return
		}
		born := time.Now()
		check := time.NewTimer(10 * time.Second)
		state := policy{}
		lastLog := time.Time{}
		authorized := false
		active := true
		for active {
			select {
			case <-ctx.Done():
				check.Stop()
				g.stop(p, false)
				<-p.ended
				log.Printf("guard: child ended after stop code=%d", p.code)
				return
			case <-p.ended:
				active = false
			case <-check.C:
				s := g.x.probe(ctx)
				if ctx.Err() != nil {
					continue
				}
				last := g.snapshot()
				act := state.decide(s, time.Since(born), g.x.inspect(time.Now()))
				g.mu.Lock()
				g.st.Misses = state.count
				g.mu.Unlock()
				event := ""
				if last.State != s.State || time.Since(lastLog) >= 5*time.Minute || s.State != ready {
					event = "probe"
					lastLog = time.Now()
				}
				g.record(event, s)
				if act == "resync" && !p.done() {
					if g.trySave(ctx, true) {
						recovery := g.x.probe(ctx)
						if recovery.State == ready {
							g.mu.Lock()
							g.st.Misses = 0
							g.mu.Unlock()
							state.decide(recovery, time.Since(born), g.x.inspect(time.Now()))
							g.record("save-recovered", recovery)
						}
					}
				}
				if act == "recover" && !p.done() {
					// The outage must still be explicit immediately before stopping.
					confirm := g.x.probe(ctx)
					d := g.x.inspect(time.Now())
					if ctx.Err() == nil && confirm.State == noWorld && confirm.Online == 0 && d.Present && d.Age >= 90 && !d.ActiveWriter {
						if g.reserve(time.Now()) {
							authorized = true
							g.stop(p, true)
							if p.done() {
								active = false
							} else {
								g.record("waiting-for-child", sample{State: "blocked"})
								for !p.done() {
									select {
									case <-p.ended:
									case <-ctx.Done():
										g.stop(p, false)
										<-p.ended
										return
									case <-time.After(period):
										s := g.x.probe(ctx)
										d := g.x.inspect(time.Now())
										if s.State == noWorld && s.Online == 0 && d.Present && d.Age >= 90 && !d.ActiveWriter {
											g.record("retry-stop-unloaded", s)
											_ = p.cmd.Process.Signal(syscall.SIGTERM)
										} else {
											g.record("waiting-for-child", sample{State: "blocked", At: time.Now().Unix()})
										}
									}
								}
								active = false
							}
						} else if state.count == 3 || state.count%10 == 0 {
							g.record("rate-limit", s)
						}
					}
				}
				check.Reset(period)
			}
		}
		check.Stop()
		if ctx.Err() != nil {
			return
		}
		g.record(fmt.Sprintf("child-exit-%d", p.code), sample{State: "offline", At: time.Now().Unix(), Online: -1})
		if !authorized && !g.reserve(time.Now()) {
			g.record("restart-circuit-open", sample{State: "blocked", Online: -1})
			<-ctx.Done()
			return
		}
		if !wait(ctx, 8*time.Second) {
			return
		}
		g.mu.Lock()
		g.st.Restarts++
		g.mu.Unlock()
	}
}

// Flock the directory itself, never any of the replaceable save files.
func exclusive(dir string) (*os.File, error) {
	f, e := os.Open(dir)
	if e != nil {
		return nil, e
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("another supervisor holds the save directory")
	}
	return f, nil
}
func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.LUTC)
	if len(os.Args) == 2 && os.Args[1] == "--health" {
		if !health() {
			os.Exit(1)
		}
		return
	}
	syscall.Umask(0077)
	os.Unsetenv("LD_PRELOAD")
	lock, e := exclusive(saved)
	if e != nil {
		log.Fatal(e)
	}
	defer lock.Close()
	if e := prepare(); e != nil {
		log.Fatal(e)
	}
	x, e := readInstance()
	if e != nil {
		log.Fatal(e)
	}
	g := &supervisor{x: x}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	closeControl, e := g.control()
	if e != nil {
		log.Fatal(e)
	}
	defer closeControl()
	g.run(ctx, os.Args[1:])
}
