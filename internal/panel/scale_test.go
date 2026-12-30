package panel

import (
	"database/sql"
	"fmt"
	"testing"

	"palconsole/internal/catalog"
	"palconsole/internal/sim"
	up "palconsole/internal/upstream"
)

// Exercise the identity and reservation stages of a full-size world without
// contacting a game. Network behavior is checked separately in tests/contract.sh.
func TestRoster32FreezeAndReserve(t *testing.T) {
	r := fixture(t)
	s := r.srv
	current, err := r.a.sample(s, true)
	if err != nil {
		t.Fatal(err)
	}
	p := current.probe
	p.GamePlayers = nil
	p.PluginPlayers = nil
	for i := 0; i < 32; i++ {
		name := fmt.Sprintf("旅人%02d", i/2)
		id, uid := sim.User(i), sim.UID(i)
		p.GamePlayers = append(p.GamePlayers, up.GamePlayer{Name: name, UserID: id, PlayerID: up.GUID(uid), Level: 10})
		p.PluginPlayers = append(p.PluginPlayers, up.PluginPlayer{Name: name, UserID: id, PlayerUID: uid, Status: "Online"})
	}
	n := 32
	p.Metrics.Online = &n
	p.PluginOnline = &n
	snap := &snapshot{At: unix(), Revision: s.Revision, World: s.World, GameSupported: true, PluginSupported: true, Codes: p.Codes, Count: &n, probe: p, Players: r.a.merge(s, p)}
	refs := []string{}
	all := map[string]bool{}
	for _, player := range snap.Players {
		if !player.Ready || player.Ref == "" || all[player.Ref] {
			t.Fatal("ambiguous roster")
		}
		all[player.Ref] = true
		refs = append(refs, player.Ref)
	}
	if len(refs) != 32 {
		t.Fatal("incorrect roster length")
	}
	targets, err := r.a.targets(s, snap, refs, up.Line{Kind: up.Item})
	if err != nil {
		t.Fatal(err)
	}
	lines := []up.Line{item(100), {Kind: up.Item, ID: "Sword", Amount: 2}}
	payload := Payload{SiteName: s.Name, Targets: targets, Lines: lines, Totals: []int{3200, 64}, Catalog: catalog.Version, Mode: "grant", Demo: true}
	actor, err := userBy(r.a.db, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err = checkPolicy(s, actor, payload, snap); err != nil {
		t.Fatal(err)
	}
	o := Order{ID: hexToken(16), Business: hexToken(16), Site: s.ID, World: s.World, Actor: actor.Name, Revision: s.Revision, UserRev: actor.Revision, Created: unix(), Confirmed: unix(), State: "running", Fingerprint: digestPayload(payload), Payload: payload}
	err = r.a.tx(func(tx *sql.Tx) error {
		if err := validateResources(tx, s, &payload, false); err != nil {
			return err
		}
		if err := quotas(tx, s, actor.Name, payload, unix()); err != nil {
			return err
		}
		if err := insertOrder(tx, o); err != nil {
			return err
		}
		return reserve(tx, o)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = o.receipts(r.a.db); err != nil {
		t.Fatal(err)
	}
	totals := map[string]int{}
	perPlayer := map[string]int{}
	receipts := map[string]bool{}
	for _, line := range o.Receipts {
		if !all[line.Ref] || receipts[line.ID] || line.State != "queued" || line.Sent != 0 {
			t.Fatal("duplicate, unplanned or dispatched receipt")
		}
		totals[line.Line.ID] += line.Line.Amount
		receipts[line.ID] = true
		perPlayer[line.Ref]++
	}
	for ref := range all {
		if perPlayer[ref] != 2 {
			t.Fatal("missing line")
		}
	}
	if len(receipts) != 64 || totals["Money"] != 3200 || totals["Sword"] != 64 {
		t.Fatal("unexpected totals", totals)
	}
	if r.writes(0) > 0 {
		t.Fatal("reservation wrote to upstream")
	}
	t.Log("32 synthetic players in 16 same-name pairs, 64 queued receipts, totals 3,200 Money + 64 Sword, no upstream writes")
}
