package panel

import (
	"bytes"
	"encoding/json"
	"github.com/pquerna/otp/totp"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"palconsole/internal/catalog"
	"palconsole/internal/sim"
	up "palconsole/internal/upstream"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPublicPrivateAndPrefix(t *testing.T) {
	c := Config{Base: "http://203.0.113.8:18080", Transport: "http"}
	if c.validate() == nil {
		t.Fatal("no plain HTTP opt-in")
	}
	c.AllowPublicHTTP = true
	if c.validate() != nil || c.secure {
		t.Fatal(c)
	}
	bad := Config{Transport: "proxy", Base: "https://console.example/pal/"}
	if bad.validate() == nil {
		t.Fatal("no trusted proxy")
	}
	bad.Trusted = []netip.Prefix{netip.MustParsePrefix("192.168.0.0/24")}
	bad.Dir = t.TempDir()
	os.Chmod(bad.Dir, 0700)
	a, e := New(bad)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	req := httptest.NewRequest("GET", "https://console.example/pal/app/bootstrap", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Real-IP", "203.0.113.2")
	for remote, want := range map[string]int{"192.168.0.1:43": 200, "203.0.113.44:44": 403} {
		r := req.Clone(req.Context())
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	a.setCookie(w, "x")
	cookie := w.Result().Cookies()[0]
	if !cookie.Secure || cookie.Path != "/pal/" || cookie.Name == c.cookie {
		t.Fatal(cookie)
	}
}
func TestTokenIsolationAndPublication(t *testing.T) {
	r := fixture(t)
	base := "/app/servers/" + r.srv.ID
	r.call("/public/"+r.srv.ID, nil, nil, 404)
	r.srv.Public = true
	r.call("/app/servers", obj{"server": r.srv, "proof": proofTest}, &r.srv, 200)
	r.call(base+"/status", nil, nil, 200)
	w := r.hit("GET", "/public/"+r.srv.ID, nil)
	if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte("players")) || bytes.Contains(w.Body.Bytes(), []byte("world")) {
		t.Fatal("public fields", w.Body)
	}
	var key struct{ ID, Token string }
	r.call(base+"/tokens", obj{"label": "read", "days": 2, "scopes": []string{"status"}, "proof": proofTest}, &key, 200)
	requestToken := func(site, scope, cred string) int {
		req := httptest.NewRequest("GET", r.a.cfg.origin+"/v1/servers/"+site+"/"+scope, nil)
		req.RemoteAddr = "192.168.1.40:999"
		req.Header.Set("Authorization", "Bearer "+cred)
		w := httptest.NewRecorder()
		r.a.ServeHTTP(w, req)
		if bytes.Contains(w.Body.Bytes(), []byte("PlayerUID")) || bytes.Contains(w.Body.Bytes(), []byte(sim.User(1))) || bytes.Contains(w.Body.Bytes(), []byte("192.0.2.")) {
			t.Fatal("data leak")
		}
		return w.Code
	}
	if requestToken(r.srv.ID, "status", "") != 401 || requestToken("another", "status", key.Token) != 403 || requestToken(r.srv.ID, "metrics", key.Token) != 403 || requestToken(r.srv.ID, "status", key.Token) != 200 {
		t.Fatal("scope isolation")
	}
	if r.hit("GET", "/v1/servers/"+r.srv.ID+"/status", nil).Code != 401 {
		t.Fatal("cookie used as token")
	}
	var result int
	for range 60 {
		result = requestToken(r.srv.ID, "status", key.Token)
	}
	if result != 429 {
		t.Fatal("rate limit", result)
	}
	r.call(base+"/tokens", obj{"id": key.ID, "proof": proofTest}, nil, 200)
	if requestToken(r.srv.ID, "status", key.Token) != 401 {
		t.Fatal("not revoked")
	}
	r.srv.Public = false
	r.call("/app/servers", obj{"server": r.srv, "proof": proofTest}, nil, 200)
	r.call("/public/"+r.srv.ID, nil, nil, 404)
}
func TestIsolationRetentionAndCache(t *testing.T) {
	r := fixture(t)
	path := "/app/servers/" + r.srv.ID
	simServer := r.a.training(r.srv.ID)
	r.fault("delay")
	n := simServer.Count("GET", "/v1/api/players")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, e := r.a.sample(r.srv, false); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	if simServer.Count("GET", "/v1/api/players") != n+1 {
		t.Fatal("unmerged")
	}
	r.fault("normal")
	detail := path + "/players/" + r.refs[0] + "/items?fresh=1"
	r.call(detail, nil, nil, 200)
	r.fault("badshape")
	w := r.hit("GET", detail, nil)
	if !strings.Contains(w.Body.String(), "Money") || !strings.Contains(w.Body.String(), `"stale":true`) {
		t.Fatal(w.Body)
	}
	r.a.db.Exec("UPDATE details SET sample=1")
	r.a.cleanup()
	w = r.hit("GET", detail, nil)
	if strings.Contains(w.Body.String(), "Money") || !strings.Contains(w.Body.String(), `"expired":true`) {
		t.Fatal(w.Body)
	}
	r.fault("normal")
	r.call(path+"/guilds", nil, nil, 200)
	r.fault("disconnect")
	w = r.hit("GET", path+"/status", nil)
	if !strings.Contains(w.Body.String(), `"count":null`) || strings.Contains(w.Body.String(), `"state":"offline"`) {
		t.Fatal("disconnection inferred")
	}
	r.fault("empty")
	w = r.hit("GET", path+"/status", nil)
	if !strings.Contains(w.Body.String(), `"count":0`) {
		t.Fatal("empty wrong")
	}
}
func TestConcurrentQuotaAndControls(t *testing.T) {
	r := fixture(t)
	r.srv.Limits[up.Item] = Limit{5, 5, 5, 5, 5}
	r.call("/app/servers", obj{"server": r.srv, "proof": proofTest}, &r.srv, 200)
	orders := []Order{r.preview(r.draft([]int{0}, item(5))), r.preview(r.draft([]int{1}, item(5)))}
	ch := make(chan int, 2)
	for _, o := range orders {
		go func() { ch <- r.hit("POST", "/app/grants/"+o.ID+"/confirm", confirmBody(o)).Code }()
	}
	a, b := <-ch, <-ch
	if a+b != 609 || a != 200 && b != 200 {
		t.Fatal(a, b)
	}
	var active Order
	for _, o := range orders {
		if r.order(o.ID).State == "running" {
			active = o
		}
	}
	path := "/app/grants/" + active.ID + "/control"
	r.call(path, obj{"action": "pause", "site": active.Site, "world": active.World}, nil, 200)
	r.run()
	r.call(path, obj{"action": "resume", "site": active.Site, "world": active.World, "proof": proofTest}, nil, 200)
	r.call(path, obj{"action": "cancel", "site": active.Site, "world": active.World}, nil, 200)
	r.run()
	if r.writes(0)+r.writes(1) != 0 {
		t.Fatal("pause/cancel failed")
	}
	o := r.preview(r.draft([]int{0}, item(5)))
	r.confirm(o, 200)
	if _, e := r.a.db.Exec("PRAGMA query_only=1"); e != nil {
		t.Fatal(e)
	}
	r.run()
	if r.writes(0) != 0 {
		t.Fatal("sent while read-only")
	}
}
func TestOperatorActionsAndPlan(t *testing.T) {
	r := fixture(t)
	for _, l := range []up.Line{{Kind: "announce", Text: "演练公告", Amount: 1}, {Kind: "save", Amount: 1}} {
		o := r.preview(r.draft(nil, l))
		r.confirm(o, 200)
		r.run()
		if r.order(o.ID).Result != "ok" {
			t.Fatal("game command")
		}
	}
	for _, k := range []string{"kick", "ban", "unban"} {
		d := r.draft([]int{1}, up.Line{Kind: k, Text: "演练核对", Amount: 1})
		if k == "kick" {
			d.Refs = []string{r.refs[0]}
		}
		if k == "unban" {
			var bans []Ban
			r.call("/app/servers/"+r.srv.ID+"/bans", nil, &bans, 200)
			if len(bans) != 1 {
				t.Fatal(bans)
			}
			d.Refs = []string{bans[0].Ref}
		}
		o := r.preview(d)
		r.confirm(o, 200)
		r.run()
		if got := r.order(o.ID); got.Result != "ok" {
			t.Fatal(got)
		}
	}
	p := Plan{Kind: "announce", Zone: "Asia/Shanghai", Text: "测试", Clock: "12:20", Until: unix() + 2*86400}
	r.call("/app/servers/"+r.srv.ID+"/plans", obj{"plan": p, "world": r.srv.World, "proof": proofTest}, &p, 200)
	r.a.db.Exec("UPDATE plans SET next=?", unix()-80)
	r.a.runPlans(unix())
	r.run()
	if r.a.training(r.srv.ID).Count("POST", "/v1/api/announce") != 1 {
		t.Fatal("caught up")
	}
	r.a.db.Exec("UPDATE plans SET next=?", unix())
	r.a.runPlans(unix())
	r.a.runPlans(unix())
	r.run()
	if r.a.training(r.srv.ID).Count("POST", "/v1/api/announce") != 2 {
		t.Fatal("schedule")
	}
	p.Zone = "America/New_York"
	p.Clock = "01:30"
	start, _ := time.Parse(time.RFC3339, "2026-11-01T04:00:00Z")
	first, _ := nextOccurrence(p, start.Unix())
	next, _ := nextOccurrence(p, first)
	if next-first < 23*3600 {
		t.Fatal("fall back fired twice")
	}
}
func TestSecretStorageAndForeignOrigin(t *testing.T) {
	r := fixture(t)
	raw := "SAMPLE_CREDENTIAL_NOT_FOR_RESPONSE"
	s := Server{Game: "http://game:8212", Plugin: "https://pd.example.com", Private: true, Name: "sample"}
	w := r.hit("POST", "/app/servers", obj{"server": s, "credentials": up.Credentials{Game: raw, Read: raw + "2"}, "proof": proofTest})
	if w.Code != 200 || strings.Contains(w.Body.String(), raw) {
		t.Fatal(w.Code)
	}
	for _, path := range []string{"panel.sqlite", "panel.sqlite-wal"} {
		data, _ := os.ReadFile(filepath.Join(r.a.dir, path))
		if bytes.Contains(data, []byte(raw)) {
			t.Fatal("stored plaintext")
		}
	}
	q := httptest.NewRequest("POST", r.a.cfg.origin+"/app/logout", nil)
	q.RemoteAddr = "192.168.1.3:4000"
	q.Header.Set("Origin", "http://other.invalid")
	q.Header.Set("Content-Type", "application/json")
	q.AddCookie(&http.Cookie{Name: r.a.cfg.cookie, Value: r.raw})
	q.Header.Set("X-CSRF-Token", r.csrf)
	w = httptest.NewRecorder()
	r.a.ServeHTTP(w, q)
	if w.Code != 403 {
		t.Fatal("origin")
	}
}

func TestCarbonLedgerCases(t *testing.T) {
	t.Run("official commands are not charged to a player", func(t *testing.T) {
		r := fixture(t)
		for range 6 {
			o := r.preview(r.draft(nil, up.Line{Kind: "save", Amount: 1}))
			r.confirm(o, 200)
			r.run()
		}
		if r.a.training(r.srv.ID).Count("POST", "/v1/api/save") != 6 {
			t.Fatal("incorrect quota")
		}
	})
	t.Run("template inside an egg shares daily budget", func(t *testing.T) {
		r := fixture(t)
		s := r.srv
		s.Limits[up.Template] = Limit{1, 1, 1, 1, 1}
		r.call("/app/servers", obj{"server": s, "proof": proofTest}, &r.srv, 200)
		res := Resource{Kind: "template", Label: "pal_test_v1.json", Enabled: true, Draft: &PalDraft{PalID: "Anubis", Level: 20, Gender: "None", PartnerSkillLevel: 1}}
		r.call("/app/servers/"+s.ID+"/library", obj{"proof": proofTest, "world": r.srv.World, "revision": r.srv.Revision, "installed": true, "resource": res}, nil, 200)
		o := r.preview(r.draft([]int{0}, up.Line{Kind: "egg", ID: "PalEgg_Fire_01", Amount: 1, File: res.Label}))
		r.confirm(o, 200)
		r.run()
		r.call("/app/grants/preview", r.draft([]int{0}, up.Line{Kind: "template", File: res.Label, Amount: 1}), nil, 409)
		r.call("/app/grants/preview", r.draft([]int{0}, up.Line{Kind: "egg", ID: "PalEgg_Dark_01", File: res.Label, Amount: 1}), nil, 409)
	})
	t.Run("recreated avatar and sampled counts", func(t *testing.T) {
		r := fixture(t)
		sn, _ := r.a.sample(r.srv, true)
		p := sn.probe
		old := p.PluginPlayers[0]
		old.PlayerUID = sim.UID(80)
		old.Status = "Offline"
		p.PluginPlayers = append(p.PluginPlayers, old)
		if !r.a.merge(r.srv, p)[0].Ready {
			t.Fatal("stale offline avatar interferes")
		}
		p.PluginPlayers[len(p.PluginPlayers)-1].Status = "Online"
		if r.a.merge(r.srv, p)[0].Ready {
			t.Fatal("conflicting online avatars")
		}
		u, _ := userBy(r.a.db, "owner")
		changed := *sn
		changed.Disagree = true
		if err := checkPolicy(r.srv, u, Payload{Catalog: catalog.Version, Lines: []up.Line{item(1)}}, &changed); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("transient outage pauses and expires", func(t *testing.T) {
		r := fixture(t)
		o := r.preview(r.draft([]int{1}, item(3)))
		r.confirm(o, 200)
		r.fault("badplugin")
		r.run()
		if r.order(o.ID).State != "paused" {
			t.Fatal("transient outage must pause")
		}
		r.a.db.Exec("UPDATE orders SET confirmed=1 WHERE id=?", o.ID)
		r.call("/app/grants/"+o.ID+"/control", obj{"proof": proofTest, "site": o.Site, "world": o.World, "action": "resume"}, nil, 409)
		r.a.expirePaused()
		if r.order(o.ID).Result != "skipped" || r.writes(1) != 0 {
			t.Fatal("expired order continued")
		}
	})
	t.Run("only owner can control plans and final slot runs", func(t *testing.T) {
		r := fixture(t)
		sub := &rig{t: t, a: r.a}
		sub.actor("guest", observer, map[string]string{r.srv.ID: r.srv.World}, nil)
		url := "/app/servers/" + r.srv.ID + "/plans"
		sub.call(url, nil, nil, 403)
		sub.call(url, obj{}, nil, 403)
		p := Plan{Kind: "save", Zone: "UTC", Clock: "13:05", Until: unix() + 2*86400}
		r.call(url, obj{"world": r.srv.World, "plan": p, "proof": proofTest}, &p, 200)
		p.Enabled = false
		r.call(url, obj{"world": r.srv.World, "plan": p}, nil, 400)
		p.Next = unix() - 2
		p.Until = p.Next
		p.Enabled = true
		r.a.db.Exec("UPDATE plans SET next=?,settings=?", p.Next, encode(p))
		r.a.runPlans(unix())
		r.run()
		if r.a.training(r.srv.ID).Count("POST", "/v1/api/save") != 1 {
			t.Fatal("missed final slot")
		}
	})
}

func TestMemberRecoveryAndMFARotation(t *testing.T) {
	r := fixture(t)
	a := r.a
	sub := &rig{t: t, a: a, srv: r.srv, refs: r.refs}
	sub.actor("helper", distributor, map[string]string{r.srv.ID: r.srv.World}, []string{"item"})
	o := sub.preview(sub.draft([]int{0}, item(2)))
	u, _ := userBy(a.db, "helper")
	var reset struct{ Invite string }
	r.call("/app/users", obj{"action": "reset", "user": u, "proof": proofTest}, &reset, 200)
	sub.call("/app/servers", nil, nil, 401)
	if r.order(o.ID).State != "expired" {
		t.Fatal("preview valid after credential reset")
	}
	var challenge struct{ Challenge, Secret string }
	sub.call("/app/setup", obj{"invite": reset.Invite, "password": pwd, "name": "helper"}, &challenge, 200)
	c, _ := totp.GenerateCode(challenge.Secret, time.Now())
	result := sub.hit("POST", "/app/setup/finish", obj{"code": c, "challenge": challenge.Challenge})
	if result.Code != 200 {
		t.Fatal(result.Code)
	}
	var before struct{ Recovery []string }
	if json.Unmarshal(result.Body.Bytes(), &before) != nil || len(before.Recovery) != 8 {
		t.Fatal("codes missing")
	}
	sub.raw = result.Result().Cookies()[0].Value
	sub.csrf = a.ref("csrf", sub.raw)
	sub.call("/app/servers", nil, nil, 200)
	sub.call("/app/totp", obj{"proof": proofTest}, &challenge, 200)
	c, _ = totp.GenerateCode(challenge.Secret, time.Now())
	sub.call("/app/totp/finish", obj{"code": c, "challenge": challenge.Challenge}, nil, 200)
	sub.call("/app/servers", nil, nil, 401)
	sub.call("/app/login", obj{"name": "helper", "password": pwd, "code": before.Recovery[0]}, nil, 401)
}
func TestEntrypointAndWorkloadIsolation(t *testing.T) {
	for origin, expected := range map[string]string{"https://example.org:443/panel/": "https://example.org", "http://127.0.0.1:80": "http://127.0.0.1"} {
		c := Config{Base: origin, Transport: strings.Split(origin, ":")[0], TLSCert: "cert", TLSKey: "key"}
		if c.validate() != nil || c.origin != expected {
			t.Fatal("origin", c.origin)
		}
	}
	root := t.TempDir()
	os.Chmod(root, 0755)
	t.Setenv("PANEL_DATA", filepath.Join(root, "panel"))
	t.Setenv("PANEL_TRANSPORT", "http")
	t.Setenv("PUBLIC_BASE_URL", "http://127.0.0.1")
	cfg, e := FromEnv()
	if e != nil {
		t.Fatal(e)
	}
	a, e := New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if st, e := os.Stat(a.dir); e != nil || st.Mode().Perm() != 0700 {
		t.Fatal("private dir not created")
	}
	for i := 0; i < 9000; i++ {
		a.guestRate.allow(strconv.Itoa(i), 1, 60)
	}
	if !a.rate.allow("verify/owner", 20, 60) || !a.traffic.allow("admin", 900, 60) {
		t.Fatal("peer rate exhaustion")
	}
	for i := 0; i < cap(a.passwords); i++ {
		a.passwords <- struct{}{}
	}
	if a.verify(&request{user: User{Name: "owner"}}, proofTest) != slowed {
		t.Fatal("password pressure misclassified")
	}
}
func TestOriginalVolumeLossAndNewerSchema(t *testing.T) {
	a := newApp(t)
	a.Close()
	if e := os.Remove(filepath.Join(a.dir, "panel.key")); e != nil {
		t.Fatal(e)
	}
	if b, e := New(a.cfg); e == nil {
		b.Close()
		t.Fatal("opened without key")
	}
	a = newApp(t)
	if _, e := a.db.Exec("PRAGMA user_version=15"); e != nil {
		t.Fatal(e)
	}
	a.Close()
	if b, e := New(a.cfg); e == nil {
		b.Close()
		t.Fatal("newer schema accepted")
	}
}

func TestLiveStorageLossAndUncertainReissue(t *testing.T) {
	t.Run("lost files stop worker", func(t *testing.T) {
		r := fixture(t)
		o := r.preview(r.draft([]int{1}, item(6)))
		r.confirm(o, 200)
		if e := os.Remove(filepath.Join(r.a.dir, "panel.key")); e != nil {
			t.Fatal(e)
		}
		r.run()
		if r.writes(1) != 0 || !r.a.blocked.Load() {
			t.Fatal("missing key did not stop delivery")
		}
		r.a.Close()
		if e := os.Remove(filepath.Join(r.a.dir, "panel.sqlite")); e != nil {
			t.Fatal(e)
		}
		if b, e := New(r.a.cfg); e == nil {
			b.Close()
			t.Fatal("re-initialized a known lost volume")
		}
	})
	t.Run("uncertain line blocks another business number", func(t *testing.T) {
		r := fixture(t)
		o := r.preview(r.draft([]int{0}, item(6)))
		r.confirm(o, 200)
		r.fault("lost")
		r.run()
		r.fault("normal")
		r.call("/app/grants/preview", r.draft([]int{0}, item(7)), nil, 409)
		if r.writes(0) != 1 {
			t.Fatal("unexpected duplicate")
		}
		// A different item and a different player are independent.
		r.preview(r.draft([]int{1}, item(6)))
		r.preview(r.draft([]int{0}, up.Line{Kind: up.Item, ID: "Sword", Amount: 1}))
		result := r.order(o.ID)
		path := "/app/grants/" + o.ID + "/control"
		data := obj{"site": o.Site, "world": "other", "action": "review", "outcome": "ok", "evidence": "隔离环境核实到账", "lineID": result.Receipts[0].ID, "proof": proofTest}
		r.call(path, data, nil, 409)
		data["world"] = o.World
		r.call(path, data, nil, 200)
		r.preview(r.draft([]int{0}, item(7)))
		if r.writes(0) != 1 {
			t.Fatal("review attempted delivery")
		}
	})
	t.Run("expired MFA proof and review", func(t *testing.T) {
		r := fixture(t)
		o := r.preview(r.draft([]int{0}, item(6)))
		if _, e := r.a.db.Exec("UPDATE sessions SET recent=0"); e != nil {
			t.Fatal(e)
		}
		r.confirm(o, 428)
		payload := confirmBody(o)
		code, _ := totp.GenerateCode("JBSWY3DPEHPK3PXP", time.Now())
		payload["proof"] = proof{Password: pwd, Code: code}
		r.call("/app/grants/"+o.ID+"/confirm", payload, nil, 200)
		r.run()
		if r.writes(0) != 1 {
			t.Fatal("fresh MFA did not authorize")
		}
	})
}
func TestCatalogAndGuildPermissions(t *testing.T) {
	r := fixture(t)
	list := catalog.Search("item", "金币", "货币")
	if len(list) == 0 || list[0].ID != "Money" || catalog.Search("item", "sword", "")[0].ID != "Sword" {
		t.Fatal("search mismatch")
	}
	var data struct {
		Calibrated bool
		Positions  []obj
		List       []guildRecord
	}
	path := "/app/servers/" + r.srv.ID
	r.call(path+"/guilds", nil, &data, 200)
	if !data.Calibrated || len(data.Positions) != 8 || len(data.List) != 1 {
		t.Fatal("wrong guild layer")
	}
	r.call(path+"/guilds?ref="+data.List[0].Ref, nil, nil, 200)
	if ok, _ := calibrate(data.List[0].Guild.Camps[:3]); ok {
		t.Fatal("unverified coordinates")
	}
	sub := &rig{t: t, a: r.a}
	sub.actor("giver", distributor, map[string]string{r.srv.ID: r.srv.World}, []string{up.Item})
	sub.call(path+"/guilds", nil, nil, 403)
	r.call(path+"/library", obj{"world": "wrong", "revision": r.srv.Revision, "resource": Resource{Kind: "template", Label: "x.json"}, "proof": proofTest}, nil, 409)
}

func TestStaticAndReadAuditSeparation(t *testing.T) {
	a := newApp(t)
	for i := 0; i < 8192; i++ {
		a.guestRate.allow(strconv.Itoa(i), 1, 60)
	}
	req := httptest.NewRequest("GET", a.cfg.origin+"/app/bootstrap", nil)
	req.RemoteAddr = "192.168.1.42:18000"
	w := httptest.NewRecorder()
	a.ServeHTTP(w, req)
	if w.Code != 200 || len(a.traffic.hits) != 0 {
		t.Fatal("login entry affected by static traffic")
	}
	for range 15 {
		if e := a.auditRead("mock", "status", "example"); e != nil {
			t.Fatal(e)
		}
	}
	if e := a.auditRead("mock", "metrics", "example"); e != nil {
		t.Fatal(e)
	}
	var total int
	if e := a.db.QueryRow("SELECT COUNT(*) FROM audit WHERE result='read'").Scan(&total); e != nil || total != 2 {
		t.Fatal(total, e)
	}
}
