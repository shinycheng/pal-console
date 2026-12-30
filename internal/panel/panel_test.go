package panel

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"palconsole/internal/catalog"
	"palconsole/internal/sim"
	up "palconsole/internal/upstream"
)

const pwd = "training-passphrase-only"

var proofTest = proof{Password: pwd}

type rig struct {
	t         *testing.T
	a         *App
	raw, csrf string
	srv       Server
	refs      []string
}

func newApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	a, e := New(Config{Dir: dir, Base: "http://192.168.1.2:18080", Transport: "http", AllowAPI: true})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(a.Close)
	return a
}
func (r *rig) hit(method, path string, body any) *httptest.ResponseRecorder {
	q := httptest.NewRequest(method, r.a.cfg.origin+r.a.cfg.prefix+strings.TrimPrefix(path, "/"), strings.NewReader(encode(body)))
	q.RemoteAddr = "192.168.1.22:40000"
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Origin", r.a.cfg.origin)
	q.Header.Set("X-CSRF-Token", r.csrf)
	q.AddCookie(&http.Cookie{Name: r.a.cfg.cookie, Value: r.raw})
	w := httptest.NewRecorder()
	r.a.ServeHTTP(w, q)
	return w
}
func (r *rig) call(path string, body any, out any, status int) {
	r.t.Helper()
	method := "POST"
	if body == nil {
		method = "GET"
	}
	w := r.hit(method, path, body)
	if w.Code != status {
		r.t.Fatalf("%s = %d expected %d (bytes=%d) %s", path, w.Code, status, w.Body.Len(), w.Body.String()[:min(w.Body.Len(), 220)])
	}
	if out != nil {
		if e := json.Unmarshal(w.Body.Bytes(), out); e != nil {
			r.t.Fatal(path, e)
		}
	}
}
func (r *rig) actor(name, role string, sites map[string]string, skills []string) {
	r.t.Helper()
	h, _ := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.MinCost)
	e := r.a.tx(func(tx *sql.Tx) error {
		_, e := tx.Exec("INSERT INTO users VALUES(?,?,1,1,?,?,?,?,0,'[]')", name, role, encode(sites), encode(skills), h, r.a.seal("totp/"+name, "JBSWY3DPEHPK3PXP"))
		if e != nil {
			return e
		}
		r.raw, e = r.a.addSession(tx, User{Name: name, Revision: 1})
		return e
	})
	if e != nil {
		r.t.Fatal(e)
	}
	r.csrf = r.a.ref("csrf", r.raw)
}
func fixture(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, a: newApp(t)}
	r.actor("owner", owner, nil, nil)
	r.call("/app/servers", obj{"server": Server{Name: "练习服", Demo: true}, "proof": proofTest}, &r.srv, 200)
	var status struct{ Snapshot snapshot }
	r.call("/app/servers/"+r.srv.ID+"/status", nil, &status, 200)
	for _, p := range status.Snapshot.Players {
		if p.Ready {
			r.refs = append(r.refs, p.Ref)
		}
	}
	if len(r.refs) != 5 {
		t.Fatal("identity mismatch", status.Snapshot.Checks, len(r.refs))
	}
	return r
}
func (r *rig) draft(indices []int, lines ...up.Line) Draft {
	d := Draft{Site: r.srv.ID, World: r.srv.World, Business: hexToken(16), Catalog: catalog.Version, Lines: lines}
	for _, i := range indices {
		d.Refs = append(d.Refs, r.refs[i])
	}
	return d
}
func (r *rig) preview(d Draft) Order {
	r.t.Helper()
	var o Order
	r.call("/app/grants/preview", d, &o, 200)
	return o
}
func confirmBody(o Order) obj {
	return obj{"proof": proofTest, "site": o.Site, "world": o.World, "business": o.Business, "fingerprint": o.Fingerprint, "acknowledge": true, "confirmSite": o.Payload.SiteName}
}
func (r *rig) confirm(o Order, status int) {
	r.t.Helper()
	r.call("/app/grants/"+o.ID+"/confirm", confirmBody(o), nil, status)
}
func (r *rig) order(id string) Order {
	r.t.Helper()
	var o Order
	r.call("/app/grants/"+id, nil, &o, 200)
	return o
}
func (r *rig) run() {
	r.t.Helper()
	for i := 0; i < 100; i++ {
		if !r.a.dispatch(r.srv.ID) {
			return
		}
	}
	r.t.Fatal("queue failed to drain")
}
func (r *rig) fault(f string) {
	if !r.a.training(r.srv.ID).Set(f) {
		r.t.Fatal("unknown scene")
	}
	r.a.invalidate(r.srv.ID)
}
func (r *rig) writes(i int) int {
	return r.a.training(r.srv.ID).Count("POST", "/v1/pdapi/give/items/"+sim.User(i))
}
func item(n int) up.Line { return up.Line{Kind: "item", ID: "Money", Amount: n} }
func TestIdempotentGrant(t *testing.T) {
	r := fixture(t)
	d := r.draft([]int{1, 1}, item(100))
	o := r.preview(d)
	if len(o.Payload.Targets) != 1 || o.Payload.Totals[0] != 100 || r.writes(1) != 0 {
		t.Fatal("preview mutated state")
	}
	if r.preview(d).ID != o.ID {
		t.Fatal("not idempotent")
	}
	d.Lines[0].Amount = 10
	r.call("/app/grants/preview", d, nil, 409)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for range 2 {
		wg.Go(func() { w := r.hit("POST", "/app/grants/"+o.ID+"/confirm", confirmBody(o)); codes <- w.Code })
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != 200 {
			t.Fatal("confirm", code)
		}
	}
	r.run()
	r.confirm(o, 200)
	r.run()
	if r.writes(1) != 1 || r.writes(0) != 0 || r.order(o.ID).Result != "ok" {
		t.Fatalf("writes %d %d %#v", r.writes(1), r.writes(0), r.order(o.ID))
	}
	dup := r.preview(r.draft([]int{1}, item(100)))
	if !dup.Payload.Repeat {
		t.Fatal("no duplicate warning")
	}
}
func TestLostResponseAndRestart(t *testing.T) {
	for _, fault := range []string{"lost", "badcount", "capacity", "partial", "crash"} {
		t.Run(fault, func(t *testing.T) {
			r := fixture(t)
			o := r.preview(r.draft([]int{0, 1}, item(50)))
			r.confirm(o, 200)
			if fault == "crash" {
				if _, e := r.a.db.Exec("UPDATE lines SET state='sending' WHERE order_id=? AND pos=0", o.ID); e != nil {
					t.Fatal(e)
				}
			} else {
				r.fault(fault)
				r.run()
				if fault == "capacity" || fault == "partial" {
					got := r.order(o.ID)
					if fault == "capacity" && got.Result != "rejected" || fault == "partial" && got.Result != "partial" {
						t.Fatal(got.Result)
					}
					return
				}
				if got := r.order(o.ID); got.Counts["unknown"] != 1 || got.State != "paused" {
					t.Fatal(got.Counts, got.State)
				}
				r.run()
			}
			if fault != "crash" && r.writes(0)+r.writes(1) != 1 {
				t.Fatal("duplicate after loss")
			}
			cfg := r.a.cfg
			r.a.Close()
			n, e := New(cfg)
			if e != nil {
				t.Fatal(e)
			}
			defer n.Close()
			after, e := byOrder(n.db, o.ID)
			if e != nil {
				t.Fatal(e)
			}
			if e = after.receipts(n.db); e != nil || after.Counts["unknown"] != 1 || after.Counts["skipped"] != 1 || n.dispatch(o.Site) {
				t.Fatal(after, e)
			}
		})
	}
}
func TestScopeWorldOfflineAndQuota(t *testing.T) {
	r := fixture(t)
	o := r.preview(r.draft([]int{0, 1, 2}, item(2)))
	r.fault("offline")
	r.confirm(o, 409)
	o = r.preview(r.draft([]int{0, 1, 2}, item(2)))
	if o.Payload.Totals[0] != 4 {
		t.Fatal(o.Payload.Totals)
	}
	r.confirm(o, 200)
	r.fault("join")
	r.run()
	if r.writes(0) != 1 || r.writes(2) != 1 || r.writes(1) != 0 || r.writes(5) != 0 {
		t.Fatal("roster changed after confirmation")
	}
	o = r.preview(r.draft([]int{1}, item(2)))
	r.fault("otherworld")
	r.confirm(o, 409)
	r.fault("normal")
	r.call("/app/grants/preview", r.draft([]int{0}, item(1)), nil, 409)
	if r.writes(1) != 0 {
		t.Fatal("cross world write")
	}
}
func TestStrictInputs(t *testing.T) {
	r := fixture(t)
	for _, l := range []up.Line{item(-1), item(0), {Kind: "item", ID: "NotInCatalog", Amount: 1}, {Kind: "template", File: "../test.json", Amount: 1}, {Kind: "template", File: "not_approved.json", Amount: 1}, {Kind: "egg", ID: "PalEgg_Fire_01", Species: "Anubis", Level: 5, File: "a.json", Amount: 1}, {Kind: "pal", ID: "Anubis", Level: 66, Amount: 1}, {Kind: "tech", Amount: -2}} {
		r.call("/app/grants/preview", r.draft([]int{0}, l), nil, 400)
	}
	r.call("/app/grants/preview", r.draft([]int{0}, item(6000), item(5000)), nil, 409)
	for _, f := range []string{"badgame", "badplugin", "denied", "badversion", "unready", "wrongid", "duplicate", "schemachange", "oldgame"} {
		if f == "denied" {
			continue
		}
		r.fault(f)
		w := r.hit("POST", "/app/grants/preview", r.draft([]int{0, 1}, item(2)))
		if w.Code < 400 {
			t.Fatal("invalid state accepted", f)
		}
	}
	if r.writes(0) > 0 {
		t.Fatal("upstream called")
	}
}
func TestAllRewardKindsAndTemplateVersion(t *testing.T) {
	r := fixture(t)
	// The bundle includes one template plus an egg backed by the same file.
	r.srv.Limits[up.Template] = Limit{2, 5, 100, 200, 150}
	r.call("/app/servers", obj{"server": r.srv, "proof": proofTest}, &r.srv, 200)
	tpl := Resource{Kind: "template", Label: "approved_v1.json", Draft: &PalDraft{PalID: "Anubis", Level: 12, PartnerSkillLevel: 1, Gender: "None"}, Enabled: true}
	path := "/app/servers/" + r.srv.ID + "/library"
	r.call(path, obj{"world": r.srv.World, "revision": r.srv.Revision, "resource": tpl, "proof": proofTest, "installed": true}, &tpl, 200)
	lines := []up.Line{item(100), {Kind: "pal", ID: "Anubis", Level: 12, Amount: 1}, {Kind: "template", File: tpl.Label, Amount: 1}, {Kind: "egg", ID: "PalEgg_Fire_01", Species: "Penguin", Level: 12, Amount: 1}, {Kind: "egg", ID: "PalEgg_Dark_01", File: tpl.Label, Amount: 1}, {Kind: "exp", Amount: 1200}, {Kind: "tech", Amount: 12}, {Kind: "ancient", Amount: 3}}
	bundle := Resource{Kind: "bundle", Label: "测试礼包", Lines: lines, Enabled: true}
	r.call(path, obj{"world": r.srv.World, "revision": r.srv.Revision, "resource": bundle, "proof": proofTest}, &bundle, 200)
	d := r.draft([]int{1})
	d.Bundle = bundle.Label
	d.Version = 1
	o := r.preview(d)
	r.confirm(o, 200)
	r.run()
	if got := r.order(o.ID); got.Result != "ok" || got.Counts["ok"] != len(lines) {
		t.Fatal(got)
	}
	d.Business = hexToken(16)
	o = r.preview(d)
	tpl.Enabled = false
	r.call(path, obj{"world": r.srv.World, "revision": r.srv.Revision, "resource": tpl, "proof": proofTest}, nil, 200)
	r.confirm(o, 400)
	for _, kind := range []string{"items", "pals", "techs", "progression", "player", "timeline"} {
		r.call("/app/servers/"+r.srv.ID+"/players/"+r.refs[1]+"/"+kind, nil, nil, 200)
	}
}
func TestScopeRevocationAndSecretFiltering(t *testing.T) {
	r := fixture(t)
	sub := &rig{t: t, a: r.a, srv: r.srv, refs: r.refs}
	sub.actor("observer", observer, map[string]string{r.srv.ID: r.srv.World}, nil)
	sub.call("/app/grants/preview", r.draft([]int{0}, item(2)), nil, 403)
	sub.call("/app/servers/"+r.srv.ID+"/players/"+r.refs[1]+"/items", nil, nil, 403)
	w := sub.hit("GET", "/app/servers/"+r.srv.ID+"/status", nil)
	for _, value := range []string{"192.0.2.33", sim.User(1), sim.UID(1), "栗子", "training-read", pwd} {
		if bytes.Contains(w.Body.Bytes(), []byte(value)) {
			t.Fatal("leak", value)
		}
	}
	sub.actor("giver", distributor, map[string]string{r.srv.ID: r.srv.World}, []string{"item"})
	sub.call("/app/grants/preview", sub.draft([]int{0}, up.Line{Kind: "kick", Amount: 1, Text: "test"}), nil, 403)
	o := sub.preview(sub.draft([]int{0}, item(1)))
	sub.confirm(o, 200)
	u, _ := userBy(r.a.db, "giver")
	u.Active = false
	r.call("/app/users", obj{"action": "update", "user": u, "proof": proofTest}, nil, 200)
	r.run()
	sub.call("/app/servers", nil, nil, 401)
	if r.writes(0) != 0 || r.order(o.ID).Result != "skipped" {
		t.Fatal("delivery after demotion")
	}
}
func TestFirstOwnerMFA(t *testing.T) {
	a := newApp(t)
	r := &rig{t: t, a: a}
	claim, e := a.IssueOwner(false)
	if e != nil {
		t.Fatal(e)
	}
	var seed struct{ Challenge, Secret string }
	r.call("/app/setup", obj{"invite": claim, "name": "服主", "password": pwd}, &seed, 200)
	code, _ := totp.GenerateCode(seed.Secret, time.Now())
	payload := obj{"challenge": seed.Challenge, "code": code}
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- r.hit("POST", "/app/setup/finish", payload) }()
	}
	wins := 0
	var recovery struct{ Recovery []string }
	for range 2 {
		w := <-results
		if w.Code == 200 {
			wins++
			json.Unmarshal(w.Body.Bytes(), &recovery)
			c := w.Result().Cookies()[0]
			if !c.HttpOnly || c.Secure || c.MaxAge != 0 || c.SameSite != http.SameSiteStrictMode {
				t.Fatal(c)
			}
			r.raw = c.Value
		}
	}
	if wins != 1 || len(recovery.Recovery) != 8 {
		t.Fatal("concurrent claim", wins)
	}
	if _, err := a.IssueOwner(false); err == nil {
		t.Fatal("claim reopened")
	}
	r.call("/app/logout", obj{}, nil, 403)
	r.csrf = a.ref("csrf", r.raw)
	r.call("/app/logout", obj{}, nil, 200)
	r.call("/app/login", obj{"name": "服主", "password": pwd, "code": code}, nil, 401)
	for _, status := range []int{200, 401} {
		r.call("/app/login", obj{"name": "服主", "password": pwd, "code": recovery.Recovery[0]}, nil, status)
	}
	if _, e := a.IssueOwner(true); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"panel.sqlite", "panel.sqlite-wal"} {
		b, _ := os.ReadFile(filepath.Join(a.dir, name))
		for _, v := range []string{claim, seed.Secret, pwd, recovery.Recovery[0]} {
			if bytes.Contains(b, []byte(v)) {
				t.Fatal("clear credential")
			}
		}
	}
}
func TestLedgerExclusive(t *testing.T) {
	a := newApp(t)
	if _, e := New(a.cfg); e == nil {
		t.Fatal("second instance opened")
	}
	if _, e := a.db.Exec("PRAGMA query_only=ON"); e != nil {
		t.Fatal(e)
	}
	if e := audit(a.db, "test", "", "test", "", ""); e == nil {
		t.Fatal("write succeeded on read only db")
	}
}
func BenchmarkStatus(b *testing.B) {
	b.Run("hash", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = digest(fmt.Sprint(i))
		}
	})
}
