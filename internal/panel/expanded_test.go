package panel

import (
	"encoding/json"
	"palconsole/internal/catalog"
	"palconsole/internal/ops"
	"palconsole/internal/sim"
	up "palconsole/internal/upstream"
	"strings"
	"testing"
)

func TestEveryNewOperation(t *testing.T) {
	r := fixture(t)
	if len(r.srv.Scopes) != len(up.Permission) {
		t.Fatal("not assigned", r.srv.Scopes)
	}
	srv := "/app/servers/" + r.srv.ID
	rc := func(key string, args ...string) *up.Secure {
		return &up.Secure{Job: &ops.Job{Action: "rcon", Name: key, Args: args}}
	}
	addr := &up.Secure{Address: "203.0.113.11"}
	data := &up.Secure{Job: &ops.Job{Action: "write", Name: "tester.json", Category: "templates", Revision: "new", Data: json.RawMessage(`{"PalID":"Anubis","Level":11,"Nickname":"never plaintext in history"}`)}}
	cases := []struct {
		l       up.Line
		targets []int
		private *up.Secure
		path    string
	}{
		{up.Line{Kind: up.Relic, ID: "CapturePower", Amount: 3}, []int{1}, nil, "give/progression/" + sim.User(1)},
		{up.Line{Kind: up.Learn, ID: "NewTech,NewRecipe", Amount: 1}, []int{1}, nil, "learntech/" + sim.User(1)},
		{up.Line{Kind: up.Forget, ID: "NewTech", Amount: 1}, []int{1}, nil, "forgettech/" + sim.User(1)},
		{up.Line{Kind: up.Spawn, ID: "SheepBall", Level: 12, Pos: &up.Options{X: -12, Y: 25, Z: 10}, Amount: 1}, nil, nil, "summon/pal"},
		{up.Line{Kind: up.NPC, ID: "NPC_01", Level: 4, Pos: &up.Options{X: 10, Y: 14, Z: 15}, Amount: 1}, nil, nil, "summon/npc"},
		{up.Line{Kind: up.Message, ID: "PlayerChat", Text: "演练消息", Amount: 1}, []int{0, 1}, nil, "SendPlayerMessage"},
		{up.Line{Kind: up.Broadcast, Text: "广播", Amount: 1}, nil, nil, "Broadcast"},
		{up.Line{Kind: up.Alert, Text: "第一行\n第二行", Amount: 1}, nil, nil, "Alert"},
		{up.Line{Kind: up.DeleteBase, ID: "10101010-1111-2222-3333-000000000001", Text: "风铃营地", Amount: 1}, nil, nil, "deletebase/10101010-1111-2222-3333-000000000001"},
		{up.Line{Kind: up.BanIP, Text: "test", Amount: 1}, nil, addr, "banip/" + addr.Address},
		{up.Line{Kind: up.UnbanIP, Text: "test", Amount: 1}, nil, addr, "unbanip/" + addr.Address},
		{up.Line{Kind: up.Reload, Amount: 1}, nil, nil, "ReloadConfig"},
		{up.Line{Kind: up.RCON, Amount: 1}, nil, rc("settime", "day"), ""},
		{up.Line{Kind: up.RCON, Amount: 1}, []int{1}, rc("renameplayer", "测试昵称"), ""},
		{up.Line{Kind: up.Settings, Amount: 1}, nil, data, ""},
	}
	for _, tt := range cases {
		t.Run(tt.l.Kind, func(t *testing.T) {
			r.t = t
			draft := r.draft(tt.targets, tt.l)
			draft.Private = tt.private
			o := r.preview(draft)
			if tt.private != nil {
				var raw string
				if err := r.a.db.QueryRow("SELECT payload FROM orders WHERE id=?", o.ID).Scan(&raw); err != nil || strings.Contains(raw, addr.Address) || strings.Contains(raw, "never plaintext") {
					t.Fatal("sensitive record")
				}
			}
			url := "/v1/pdapi/" + tt.path
			if tt.path != "" && r.a.training(r.srv.ID).Count("POST", url) != 0 {
				t.Fatal("preview wrote")
			}
			if up.Dangerous(tt.l.Kind) {
				v := confirmBody(o)
				if tt.l.Kind == up.DeleteBase || tt.l.Kind == up.Settings || tt.l.Kind == up.RCON || tt.l.Kind == up.BanIP || tt.l.Kind == up.Forget {
					v["confirmSite"] = "another"
					r.call("/app/grants/"+o.ID+"/confirm", v, nil, 409)
					v["confirmSite"] = o.Payload.SiteName
				}
				v["acknowledge"] = false
				r.call("/app/grants/"+o.ID+"/confirm", v, nil, 409)
			}
			r.confirm(o, 200)
			r.confirm(o, 200)
			r.run()
			result := r.order(o.ID)
			if result.Result != "ok" {
				t.Fatal(result.Result, result.Receipts)
			}
			if tt.path != "" && r.a.training(r.srv.ID).Count("POST", url) != max(1, len(tt.targets)) {
				t.Fatal("network count mismatch")
			}
		})
		r.t = t
	}
	r.call(srv+"/ban-history", obj{"world": r.srv.World, "filters": obj{"active": "false"}}, nil, 200)
	for _, action := range []string{"status", "commands", "documents", "logs"} {
		r.call(srv+"/manage", obj{"world": r.srv.World, "revision": r.srv.Revision, "job": obj{"action": action}}, nil, 200)
	}
	r.call(srv+"/manage", obj{"world": r.srv.World, "revision": r.srv.Revision, "job": rc("settime", "day").Job}, nil, 403)
	r.call("/app/grants/preview", r.draft(nil, cases[8].l), nil, 409)
}
func TestDefaultScopeGrants(t *testing.T) {
	r := fixture(t)
	t.Setenv("PAL_GUARD_GAME", "http://g:8212")
	t.Setenv("PAL_GUARD_SOCKET", "/test/guard.sock")
	for _, c := range []struct {
		grant, mod string
		auto       bool
		expected   int
	}{{"", "", false, 0}, {"", "", true, 4}, {"training", "", true, 12}, {"training", "ops", true, len(up.Permission)}} {
		s := Server{Name: "example", Game: "http://g:8212", Plugin: "http://p:17993"}
		r.call("/app/servers", obj{"server": s, "credentials": up.Credentials{Game: "game", Read: "read", Grant: c.grant, Mod: c.mod}, "auto": c.auto, "proof": proofTest}, &s, 200)
		if len(s.Scopes) != c.expected || s.Paired || s.World != "" {
			t.Fatalf("unexpected %v", s.Scopes)
		}
	}
}
func TestOwnerToolSafety(t *testing.T) {
	r := fixture(t)
	for _, role := range []string{operator, observer, distributor} {
		sub := &rig{a: r.a, srv: r.srv, refs: r.refs, t: t}
		sub.actor("member_"+role, role, map[string]string{r.srv.ID: r.srv.World}, []string{up.RCON, up.Settings, up.BanIP, "learntech", "reload"})
		sub.call("/app/servers/"+r.srv.ID+"/manage", obj{"job": obj{"action": "logs"}}, nil, 403)
		sub.call("/app/servers/"+r.srv.ID+"/ban-history", obj{}, nil, 403)
		sub.call("/app/grants/preview", r.draft(nil, up.Line{Kind: up.Reload, Amount: 1}), nil, 403)
	}
	for _, ip := range []string{"127.0.0.1", "172.25.0.1", "192.168.0.1", "0.0.0.0", "224.0.0.1", "203.0.113.2/24"} {
		d := r.draft(nil, up.Line{Kind: up.BanIP, Amount: 1, Text: "demo"})
		d.Private = &up.Secure{Address: ip}
		r.call("/app/grants/preview", d, nil, 400)
	}
	r.call("/app/grants/preview", r.draft(nil, up.Line{Kind: up.RCON, Amount: 1, Vault: "bad"}), nil, 400)
}
func TestNewFieldsAndCache(t *testing.T) {
	r := fixture(t)
	for _, entry := range []struct{ page, value string }{{"pals", "IVs / HP"}, {"pals", "搬运工"}, {"items", "总格数"}, {"items", "已用"}, {"progression", "totalBossDefeatCount"}} {
		for n := 0; n < 2; n++ {
			url := "/app/servers/" + r.srv.ID + "/players/" + r.refs[1] + "/" + entry.page
			w := r.hit("GET", url, nil)
			if w.Code != 200 || !strings.Contains(w.Body.String(), entry.value) {
				t.Fatal(entry, n, w.Body.String()[:min(600, w.Body.Len())])
			}
		}
	}
}

func TestOwnerUpgradePreservesWorldAndHistory(t *testing.T) {
	r := fixture(t)
	s := r.srv
	order := r.preview(r.draft([]int{0}, item(2)))
	r.confirm(order, 200)
	r.run()
	var e error
	cfg := r.a.cfg
	t.Setenv("PAL_GUARD_GAME", "http://game:8212")
	t.Setenv("PAL_GUARD_SOCKET", "/example/guard.sock")
	s.Game = "http://game:8212/v1/api"
	s.Plugin = "http://game:17993/v1/pdapi"
	s.Demo = false
	s.Scopes = []string{up.Item}
	k := up.Credentials{Game: "test-only-not-live", Read: "test-ro", Grant: "test-give"}
	s.Has = keyflags(k)
	if _, e = r.a.db.Exec("UPDATE servers SET config=?,secret=? WHERE id=?", encode(s), r.a.seal("server/"+s.ID, encode(k)), s.ID); e != nil {
		t.Fatal(e)
	}
	body := obj{"world": s.World, "game": s.Game, "plugin": s.Plugin, "mod": "test-ops-secret"}
	if ConfigureOwner(cfg, []byte(encode(body))) == nil {
		t.Fatal("accepted two active processes")
	}
	r.a.Close()
	badReq := obj{"world": s.World, "game": s.Game, "plugin": "http://another:8222", "mod": "other-test-value"}
	if ConfigureOwner(cfg, []byte(encode(badReq))) == nil {
		t.Fatal("accepted other address")
	}
	if e = ConfigureOwner(cfg, []byte(encode(body))); e != nil {
		t.Fatal(e)
	}
	app, e := New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer app.Close()
	fresh, e := serverBy(app.db, s.ID)
	if e != nil || fresh.World != s.World || !fresh.Paired || len(fresh.Scopes) != len(up.Permission) || fresh.Revision != s.Revision+1 {
		t.Fatal("lost world or permission mapping")
	}
	set, e := app.credentials(fresh)
	if e != nil || set.Read != k.Read || set.Grant != k.Grant || set.Mod != body["mod"] || strings.Contains(encode(fresh), set.Mod) {
		t.Fatal("credential boundary")
	}
	prev, e := byOrder(app.db, order.ID)
	if e != nil || prev.State != "closed" || prev.Actor != "owner" {
		t.Fatal("lost order")
	}
}

func TestTemplateSummonPolicy(t *testing.T) {
	r := fixture(t)
	tpl := Resource{Kind: "template", Label: "summon_v1.json", Draft: &PalDraft{PalID: "Anubis", Level: 12, PartnerSkillLevel: 1, Gender: "None"}, Enabled: true}
	path := "/app/servers/" + r.srv.ID + "/library"
	r.call(path, obj{"world": r.srv.World, "revision": r.srv.Revision, "resource": tpl, "proof": proofTest, "installed": true}, &tpl, 200)
	summon := up.Line{Kind: up.Spawn, File: tpl.Label, Amount: 1, Pos: &up.Options{X: 1}}
	plain := up.Line{Kind: up.Spawn, ID: "Anubis", Level: 12, Pos: &up.Options{X: 1}, Amount: 1}
	srv := r.srv
	srv.Scopes = []string{up.Spawn}
	r.call("/app/servers", obj{"server": srv, "proof": proofTest}, &r.srv, 200)
	r.call("/app/grants/preview", r.draft(nil, summon), nil, 403)
	r.preview(r.draft(nil, plain))
	r.srv.Scopes = []string{up.Spawn, up.Template}
	r.srv.Limits[up.Template] = Limit{1, 5, 100, 200, 1}
	r.call("/app/servers", obj{"server": r.srv, "proof": proofTest}, &r.srv, 200)
	o := r.preview(r.draft(nil, summon))
	if o.Payload.Templates[tpl.Label] != tpl.Version {
		t.Fatal("missing template version")
	}
	r.confirm(o, 200)
	r.run()
	if r.order(o.ID).Result != "ok" || r.a.training(r.srv.ID).Count("POST", "/v1/pdapi/summon/pal") != 1 {
		t.Fatal("expected a single authorized summon")
	}
	r.call("/app/grants/preview", r.draft(nil, summon), nil, 409)
	r.call("/app/grants/preview", r.draft([]int{0}, up.Line{Kind: up.Template, Amount: 1, File: tpl.Label}), nil, 409)
	r.preview(r.draft(nil, plain))
	// Server-side role restrictions apply even if a bad import included both abilities.
	for _, role := range []string{operator, distributor, observer} {
		member := *r
		member.actor("member-"+role, role, map[string]string{r.srv.ID: r.srv.World}, []string{up.Template, up.Spawn})
		member.call("/app/grants/preview", member.draft(nil, summon), nil, 403)
	}
}

func TestTemplateSummonRechecksBeforeSending(t *testing.T) {
	r := fixture(t)
	tpl := Resource{Kind: "template", Label: "latest.json", Draft: &PalDraft{PalID: "Anubis", Level: 10, PartnerSkillLevel: 1, Gender: "None"}, Enabled: true}
	r.call("/app/servers/"+r.srv.ID+"/library", obj{"world": r.srv.World, "revision": r.srv.Revision, "resource": tpl, "proof": proofTest, "installed": true}, &tpl, 200)
	o := r.preview(r.draft(nil, up.Line{Kind: up.Spawn, File: tpl.Label, Amount: 1, Pos: &up.Options{X: 1}}))
	r.confirm(o, 200)
	stored, err := byOrder(r.a.db, o.ID)
	if err != nil || currentPolicy(r.a.db, stored, false) != nil {
		t.Fatal("expected authorized order before revocation", err)
	}
	// Exercise revalidation even with no revision bump in a legacy record.
	r.srv.Scopes = []string{up.Spawn}
	if _, err := r.a.db.Exec("UPDATE servers SET config=? WHERE id=?", encode(r.srv), r.srv.ID); err != nil {
		t.Fatal(err)
	}
	if currentPolicy(r.a.db, stored, false) != forbidden {
		t.Fatal("template permission missing at dispatch")
	}
	r.run()
	if r.a.training(r.srv.ID).Count("POST", "/v1/pdapi/summon/pal") != 0 {
		t.Fatal("summoned after template permission was revoked")
	}
}
func TestSaveRequiresHealthyWorldNotPlayers(t *testing.T) {
	r := fixture(t)
	sn, err := r.a.sample(r.srv, true)
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	sn.Metrics.Online, sn.Count = &zero, &zero
	sn.Disagree = false
	sn.Players = nil
	u := User{Name: "owner", Active: true, Role: owner}
	p := Payload{Catalog: catalog.Version, Lines: []up.Line{{Kind: up.Save, Amount: 1}}}
	if err := checkPolicy(r.srv, u, p, sn); err != nil {
		t.Fatal("a healthy empty world can save", err)
	}
	sn.Metrics.FPS = nil
	if err := checkPolicy(r.srv, u, p, sn); err == nil {
		t.Fatal("no fps")
	}
	sn.World = ""
	if err := checkPolicy(r.srv, u, p, sn); err == nil {
		t.Fatal("no world")
	}
}
