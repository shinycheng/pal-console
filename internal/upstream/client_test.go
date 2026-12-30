package upstream

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }
func TestNormalization(t *testing.T) {
	for _, u := range []string{"", "ftp://remote", "https://localhost", "http://127.0.0.1", "http://[::1]:4000", "http://0.0.0.0:8212", "http://[fd00:ec2::254]", "http://169.254.169.254", "http://remote/a?port=80", "https://test:password@host", "https://test/a/%2e%2e/b", "http://x:0", "http://x:65536", "http://host/../a", "http://x/v1/api/v1/api", "http://x/v1/pdapi/", "http://x/#"} {
		if _, e := Normalize(u, GameRoot); e == nil {
			t.Fatalf("accepted %q", u)
		}
	}
	for _, u := range []string{"http://palworld-server:8212", "https://my.gw.example:4443/private/team", "http://192.168.10.1:5010", "https://[fd00::1]:4500"} {
		for _, suffix := range []string{"", "/", "/v1/api///"} {
			if got, e := Normalize(u+suffix, GameRoot); e != nil || got != u+GameRoot {
				t.Fatal(got, e)
			}
		}
	}
	for _, v := range []string{"::ffff:127.0.0.1", "169.254.169.254", "100.100.100.200", "fe80::1", "fd00:ec2::254", "0.0.0.0", "224.1.1.1", "168.63.129.16"} {
		if permitted(netip.MustParseAddr(v), true) {
			t.Fatal("should block", v)
		}
	}
	p := netip.MustParseAddr("172.19.1.1")
	if permitted(p, false) || !permitted(p, true) {
		t.Fatal("explicit private consent missing")
	}
	if !Origin("http://127.0.0.1:17993") || Origin("http://host/path") || Origin("http://host\n") {
		t.Fatal("origin")
	}
}
func TestResponses(t *testing.T) {
	const id = "steam_12345678901234567"
	cfg := Config{Plugin: "http://pd/v1/pdapi", Origin: "http://host", Keys: Credentials{Grant: "training"}}
	for _, tc := range []struct {
		code  int
		body  string
		state string
	}{
		{200, `{"Granted":{"Items":5}}`, "ok"}, {200, `{"Granted":{"Items":4}}`, "unknown"}, {200, "bad", "unknown"},
		{200, `{"Error":{"Code":"FAIL"},"Granted":{"Items":5}}`, "unknown"}, {500, `{}`, "unknown"},
		{404, `{"Error":{"Code":"PLAYER_NOT_FOUND"}}`, "rejected"},
		{409, `{"Error":{"Code":"PLAYER_OFFLINE"}}`, "rejected"},
		{422, `{"Error":{"Code":"VALIDATION_FAILED"}}`, "rejected"},
		{404, `{}`, "unknown"}, {409, `{}`, "unknown"}, {422, `{}`, "unknown"}, {204, "", "unknown"},
		{400, `{"Error":{"Code":"VALIDATION_FAILED"}}`, "rejected"}, {400, `{"Error":{"Code":"REQUEST_FAILED"}}`, "unknown"}, {403, "", "rejected"}, {307, "", "unknown"},
	} {
		count := 0
		c := New(cfg, transport(func(q *http.Request) (*http.Response, error) {
			count++
			if q.URL.String() != cfg.Plugin+"/give/items/"+id || q.Method != "POST" || q.Header.Get("Authorization") != "Bearer training" || q.Header.Get("Origin") != cfg.Origin || q.GetBody != nil {
				t.Fatal(q.URL)
			}
			var body struct {
				Items []struct {
					ItemID string
					Count  int
				}
			}
			if json.NewDecoder(q.Body).Decode(&body) != nil || len(body.Items) != 1 || body.Items[0].ItemID != "Money" || body.Items[0].Count != 5 {
				t.Fatal(body)
			}
			return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body)), Header: http.Header{"Location": {"http://unregistered.invalid/"}}, Request: q}, nil
		}))
		if r := c.Execute(context.Background(), id, Line{Kind: Item, ID: "Money", Amount: 5}); r.State != tc.state || count != 1 {
			t.Fatal(tc, r, count)
		}
		if r := c.Execute(context.Background(), "../name", Line{Kind: Item, ID: "Money", Amount: 5}); r.State != "rejected" || count != 1 {
			t.Fatal(r, count)
		}
	}
}

func TestOfficialEmpty204(t *testing.T) {
	for _, kind := range []string{Save, Announce} {
		calls := 0
		cfg := Config{Game: "https://original.invalid/v1/api", Keys: Credentials{Game: "mock"}}
		c := New(cfg, transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Path != "/v1/api/"+kind {
				t.Fatal(r.URL.Path)
			}
			user, p, ok := r.BasicAuth()
			if !ok || user != "admin" || p != "mock" {
				t.Fatal("missing session")
			}
			return &http.Response{StatusCode: 204, Request: r, Body: http.NoBody, Header: make(http.Header)}, nil
		}))
		l := Line{Kind: kind, Amount: 1}
		if kind == Announce {
			l.Text = "lab"
		}
		res := c.Execute(context.Background(), "", l)
		if calls != 1 || res.State != "ok" {
			t.Fatal(kind, calls, res.State)
		}
	}
}

func TestMalformedCommandsNeverSent(t *testing.T) {
	ctx := context.Background()
	target := "steam_training"
	if !ValidAccount(target) {
		t.Fatal("fixture account")
	}
	client := New(Config{Game: "https://game.invalid/v1/api", Plugin: "https://pd.invalid/v1/pdapi", Keys: Credentials{Game: "test", Grant: "test-grant", Mod: "test-mod"}}, transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid command reached the transport")
		return nil, nil
	}))
	for _, l := range []Line{
		{Kind: Item, ID: "Money", Amount: MaxAmount + 1},
		{Kind: Item, ID: "bad/name", Amount: 1},
		{Kind: Pal, ID: "Anubis", Level: 12, Amount: 2},
		{Kind: Pal, ID: "Anubis", Level: 66, Amount: 1},
		{Kind: Template, File: "demo.json", Amount: 2},
		{Kind: Egg, ID: "sample", File: "demo.json", Level: 1, Amount: 1},
		{Kind: Egg, ID: "sample", Species: "invalid pal", Level: 10, Amount: 1},
		{Kind: Egg, ID: "sample", Species: "Anubis", Level: 10, Amount: 2},
		{Kind: Announce, Text: "test", Amount: 2},
		{Kind: Announce, Text: "", Amount: 1},
		{Kind: Save, Amount: 2},
		{Kind: Kick, Text: "test", Amount: 2},
		{Kind: Relic, ID: Relics[0], Amount: MaxAmount + 1},
		{Kind: Spawn, ID: "Anubis", Level: 1, Pos: &Options{X: math.NaN()}, Amount: 1},
		{Kind: NPC, ID: "any", Level: 1, Pos: &Options{Z: math.Inf(1)}, Amount: 1},
	} {
		if v := client.Execute(ctx, target, l); v.State != "rejected" {
			t.Fatal(l.Kind, v)
		}
		if l.Kind == Relic && client.GrantRelic(ctx, target, l).State != "rejected" {
			t.Fatal("direct relic")
		}
	}
}

func TestOptionalSuccessCannotContradictReceipt(t *testing.T) {
	cfg := Config{Plugin: "https://fixture.invalid/v1/pdapi", Keys: Credentials{Mod: "fixture-mod", Grant: "fixture-grant"}}
	const id = "10101010-1111-2222-3333-000000000001"
	for _, tc := range []struct {
		l     Line
		reply string
	}{
		{Line{Kind: Learn, ID: "Tech", Amount: 1}, `"UnlockedCount":0,"Unlocked":[],"Skipped":["Tech"]`},
		{Line{Kind: Forget, ID: "Tech", Amount: 1}, `"ForgottenCount":1,"Forgotten":["Tech"]`},
		{Line{Kind: Spawn, ID: "SheepBall", Amount: 1, Level: 4, Pos: &Options{X: 1}}, `"Summoned":{"Type":"Pal","PalID":"SheepBall","Level":4,"X":1,"Y":0,"Z":0}`},
		{Line{Kind: NPC, ID: "Actor", Amount: 1, Level: 3, Pos: &Options{X: 2}}, `"Summoned":{"Type":"NPC","NPCID":"Actor","Level":3,"X":2,"Y":0,"Z":0}`},
		{Line{Kind: DeleteBase, ID: id, Text: "Fixture", Amount: 1}, `"BaseCamp":{"ID":"` + id + `"},"Deleted":{"BaseCampPals":1}`},
		{Line{Kind: Item, ID: "Money", Amount: 2}, `"Granted":{"Items":2}`},
	} {
		for _, flag := range []string{"", "true", "false", "null", `"false"`} {
			payload := "{" + tc.reply
			if flag != "" {
				payload += `,"Success":` + flag
			}
			payload += "}"
			sends := 0
			c := New(cfg, transport(func(q *http.Request) (*http.Response, error) {
				sends++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload)), Header: http.Header{}, Request: q}, nil
			}))
			want := "ok"
			if flag != "" && flag != "true" {
				want = "unknown"
			}
			result := c.Execute(context.Background(), "steam_training", tc.l)
			if result.State != want || sends != 1 {
				t.Fatalf("%s flag %q: %v sends %d", tc.l.Kind, flag, result, sends)
			}
		}
	}
}
