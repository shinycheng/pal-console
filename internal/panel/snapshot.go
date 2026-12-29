package panel

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	up "palconsole/internal/upstream"
	"sort"
	"strings"
	"time"
)

type Player struct {
	Ref          string  `json:"ref,omitempty"`
	Name         string  `json:"name"`
	Platform     string  `json:"platform"`
	Hint         string  `json:"hint,omitempty"`
	Guild        string  `json:"guild,omitempty"`
	State        string  `json:"state"`
	Ready        bool    `json:"ready"`
	Level        int     `json:"level"`
	Ping         float64 `json:"ping"`
	Seen         int64   `json:"seen"`
	account, uid string
}
type snapshot struct {
	At              int64              `json:"at"`
	Revision        int                `json:"revision"`
	World           string             `json:"world"`
	Name            string             `json:"name"`
	Game            string             `json:"game"`
	Plugin          string             `json:"plugin"`
	Metrics         up.Metrics         `json:"metrics"`
	Checks          map[string]string  `json:"checks"`
	Codes           map[string]up.Code `json:"codes"`
	Success         map[string]int64   `json:"success"`
	Players         []Player           `json:"players"`
	Count           *int               `json:"count"`
	PluginOnline    *int               `json:"pluginOnline"`
	Disagree        bool               `json:"disagree"`
	GameSupported   bool               `json:"gameSupported"`
	PluginSupported bool               `json:"pluginSupported"`
	probe           up.Probe
	delay           int64
}

func (s *snapshot) find(ref string) *Player {
	if ref == "" {
		return nil
	}
	for i := range s.Players {
		if s.Players[i].Ref == ref {
			return &s.Players[i]
		}
	}
	return nil
}
func hint(account string) (string, string) {
	if !up.ValidAccount(account) {
		return "未知", ""
	}
	pieces := strings.SplitN(account, "_", 2)
	suffix := pieces[1]
	if len(suffix) <= 4 {
		return strings.ToUpper(pieces[0]), "••••"
	}
	return strings.ToUpper(pieces[0]), "••••" + suffix[len(suffix)-4:]
}
func statusOnline(v string) bool {
	switch strings.ToLower(v) {
	case "online", "connected", "loggedin", "logged_in", "in_game", "ingame":
		return true
	}
	return false
}
func (a *App) merge(s Server, p up.Probe) []Player {
	result := []Player{}
	games := map[string]int{}
	pg := map[string][]up.PluginPlayer{}
	uids := map[string]int{}
	gids := map[string]int{}
	for _, g := range p.GamePlayers {
		games[g.UserID]++
		gids[up.GUID(g.PlayerID)]++
	}
	for _, d := range p.PluginPlayers {
		pg[d.UserID] = append(pg[d.UserID], d)
		uids[up.GUID(d.PlayerUID)]++
	}
	mk := func(id, uid, name string) Player {
		platform, tail := hint(id)
		r := Player{account: id, uid: up.GUID(uid), Platform: platform, Hint: tail, Name: up.Clean(name, 48), State: "unknown"}
		if r.Name == "" {
			r.Name = "角色未就绪"
		}
		if p.Info.World != "" && up.ValidAccount(id) && r.uid != "" {
			r.Ref = a.ref("player", s.ID, p.Info.World, id, r.uid)
		}
		return r
	}
	for _, g := range p.GamePlayers {
		r := mk(g.UserID, g.PlayerID, g.Name)
		r.Level = g.Level
		r.Ping = g.Ping
		r.Seen = unix()
		r.State = "online"
		d := pg[g.UserID]
		// A recreated character can coexist with a known, explicitly offline predecessor.
		if len(d) > 1 {
			var matching []up.PluginPlayer
			safe := true
			for _, entry := range d {
				uid := up.GUID(entry.PlayerUID)
				if uid == r.uid && statusOnline(entry.Status) {
					matching = append(matching, entry)
				} else if !strings.EqualFold(entry.Status, "offline") || uid == "" || uid == r.uid || uids[uid] != 1 {
					safe = false
				}
			}
			if safe && len(matching) == 1 {
				d = matching
			}
		}
		if r.Ref == "" || g.Name == "" || g.Level <= 0 {
			r.State = "pending"
			r.Ref = ""
		} else if games[g.UserID] != 1 || gids[r.uid] != 1 || len(d) > 1 {
			r.State = "ambiguous"
			r.Ref = ""
		} else if len(d) == 1 {
			peer := d[0]
			if up.GUID(peer.PlayerUID) != r.uid || uids[r.uid] != 1 {
				r.State = "ambiguous"
				r.Ref = ""
			} else if !statusOnline(peer.Status) || peer.Name != g.Name {
				r.State = "pending"
			} else {
				r.Guild = up.Clean(peer.GuildName, 48)
				r.Ready = p.GameSupported() && p.PluginSupported()
			}
		}
		result = append(result, r)
	}
	for _, d := range p.PluginPlayers {
		if games[d.UserID] > 0 {
			continue
		}
		r := mk(d.UserID, d.PlayerUID, d.Name)
		r.Guild = up.Clean(d.GuildName, 48)
		if len(pg[d.UserID]) != 1 || uids[r.uid] != 1 {
			r.Ref = ""
			r.State = "ambiguous"
		} else if p.Codes["players"] == up.OK && !statusOnline(d.Status) {
			r.State = "offline"
		}
		result = append(result, r)
	}
	return result
}
func (a *App) cached(id string) *snapshot {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	return a.cache[id]
}
func (a *App) sample(s Server, fresh bool) (*snapshot, error) {
	if !s.Active {
		return nil, conflict("当前站点已停用")
	}
	if !fresh {
		a.busy.Store(s.ID, unix())
	}
	prev := a.cached(s.ID)
	if prev != nil && prev.Revision == s.Revision && !fresh && unix()-prev.At < prev.delay {
		return prev, nil
	}
	// Pre-send checks never join an older sample that started before confirmation.
	read := func() (any, error) {
		select {
		case a.slots <- struct{}{}:
			defer func() { <-a.slots }()
		case <-a.ctx.Done():
			return nil, a.ctx.Err()
		}
		lock := a.siteLock("sample/" + s.ID)
		lock.Lock()
		defer lock.Unlock()
		prev := a.cached(s.ID)
		if prev != nil && prev.Revision != s.Revision {
			prev = nil
		}
		if prev != nil && !fresh && unix()-prev.At < prev.delay {
			return prev, nil
		}
		c, e := a.client(s)
		if e != nil {
			return nil, e
		}
		ctx, cancel := context.WithTimeout(a.ctx, 9*time.Second)
		defer cancel()
		p := c.Probe(ctx)
		snap := &snapshot{At: unix(), Revision: s.Revision, World: p.Info.World, Name: up.Clean(p.Info.Server, 64), Game: up.Clean(p.Info.Version, 40), Plugin: up.Clean(p.Version, 32), Metrics: p.Metrics, Checks: map[string]string{}, Codes: p.Codes, Success: map[string]int64{}, Players: a.merge(s, p), probe: p, delay: 8, GameSupported: p.GameSupported(), PluginSupported: p.PluginSupported()}
		snap.PluginOnline = p.PluginOnline
		if p.GameSupported() {
			snap.Game = "v" + up.GameVersion
		}
		if p.Codes["players"] == up.OK {
			n := len(p.GamePlayers)
			snap.Count = &n
			snap.Disagree = p.Metrics.Online != nil && *p.Metrics.Online != n
		}
		if prev != nil && snap.World != "" && prev.World != "" && snap.World != prev.World {
			prev = nil
		}
		for k, v := range p.Codes {
			snap.Checks[k] = v.Text()
			if v == up.OK {
				snap.Success[k] = snap.At
			} else if prev != nil {
				snap.Success[k] = prev.Success[k]
			}
		}
		if p.Codes["players"] != up.OK && p.Codes["roster"] != up.OK && prev != nil {
			snap.delay = min(prev.delay*2, 120)
		}
		if e := a.recordSample(s, prev, snap); e != nil {
			return nil, e
		}
		a.cacheMu.Lock()
		a.cache[s.ID] = snap
		a.cacheMu.Unlock()
		return snap, nil
	}
	var v any
	var e error
	if fresh {
		v, e = read()
	} else {
		v, e, _ = a.sampleGroup.Do(fmt.Sprintf("%s/%d", s.ID, s.Revision), read)
	}
	if e != nil {
		return nil, e
	}
	return v.(*snapshot), nil
}
func (a *App) recordSample(s Server, prev, now *snapshot) error {
	return a.tx(func(tx *sql.Tx) error {
		var rev int
		if tx.QueryRow("SELECT rev FROM servers WHERE id=?", s.ID).Scan(&rev) != nil || rev != s.Revision {
			return conflict("本次采集期间站点配置已变化")
		}
		w := now.World
		if w != "" && s.World != "" && w != s.World {
			if _, e := tx.Exec("INSERT OR IGNORE INTO meta VALUES(?,?)", "drift/"+s.ID, w); e != nil {
				return e
			}
			if _, e := tx.Exec("UPDATE orders SET state='expired' WHERE site=? AND state='preview'", s.ID); e != nil {
				return e
			}
			return nil
		}
		if w == "" {
			return nil
		}
		if now.Codes["metrics"] == up.OK && (prev == nil || prev.At/15 != now.At/15 || prev.Codes["metrics"] != up.OK) {
			if _, e := tx.Exec("INSERT OR REPLACE INTO samples VALUES(?,?,?,?)", s.ID, w, now.At, encode(now.Metrics)); e != nil {
				return e
			}
		}
		online := map[string]bool{}
		reliable := now.Count != nil && !now.Disagree
		for _, p := range now.Players {
			if p.State == "pending" || p.State == "ambiguous" {
				reliable = false
			}
			if p.Ref == "" || p.State != "online" {
				continue
			}
			online[p.Ref] = true
			if _, e := tx.Exec("INSERT INTO people VALUES(?,?,?,?,?) ON CONFLICT(site,world,ref) DO UPDATE SET summary=excluded.summary,lastseen=excluded.lastseen", s.ID, w, p.Ref, encode(p), now.At); e != nil {
				return e
			}
		}
		logEvent := func(ref, event string) error {
			_, e := tx.Exec("INSERT INTO events(site,world,ref,event,at) VALUES(?,?,?,?,?)", s.ID, w, ref, event, now.At)
			return e
		}
		if prev == nil || prev.World != w {
			return nil
		}
		if !reliable {
			if prev.Count != nil && now.Count == nil {
				return logEvent("", "unknown")
			}
			return nil
		}
		if prev.Count == nil || prev.Disagree || now.At-prev.At > 120 {
			return nil
		}
		for _, p := range prev.Players {
			if p.State == "pending" || p.State == "ambiguous" {
				return nil
			}
		}
		for _, p := range prev.Players {
			if p.Ref != "" && p.State == "online" && !online[p.Ref] {
				if e := logEvent(p.Ref, "leave"); e != nil {
					return e
				}
			}
		}
		for ref := range online {
			if old := prev.find(ref); old == nil || old.State != "online" {
				if e := logEvent(ref, "join"); e != nil {
					return e
				}
			}
		}
		return nil
	})
}
func (a *App) known(id, w string, now *snapshot) ([]Player, error) {
	out := append([]Player{}, now.Players...)
	seen := map[string]int{}
	for i, p := range out {
		if p.Ref != "" {
			seen[p.Ref] = i
		}
	}
	rows, e := a.db.Query("SELECT summary,lastseen FROM people WHERE site=? AND world=? ORDER BY lastseen DESC LIMIT 2000", id, w)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var at int64
		var p Player
		if e = rows.Scan(&raw, &at); e != nil {
			return nil, e
		}
		if json.Unmarshal([]byte(raw), &p) != nil {
			continue
		}
		if idx, ok := seen[p.Ref]; ok {
			if out[idx].Seen == 0 {
				out[idx].Seen = at
				out[idx].Level = p.Level
			}
			continue
		}
		p.Ready = false
		p.State = "unknown"
		if now.Count != nil && now.World == w && !now.Disagree {
			p.State = "offline"
		}
		p.Seen = at
		out = append(out, p)
	}
	return out, rows.Err()
}

func (a *App) status(q *request, id string, force bool) (any, error) {
	s, e := a.getSite(q, id)
	if e != nil {
		return nil, e
	}
	if force && !a.rate.allow("test/"+id, 15, 60) {
		return nil, slowed
	}
	sn, e := a.sample(s, force)
	if a.blocked.Load() {
		return nil, dbFault
	}
	if e != nil {
		return nil, e
	}
	drift := a.drift(id)
	if drift && q.user.Role != owner {
		return nil, conflict("世界发生变化，等待服主核对")
	}
	view := *sn
	canSee := q.user.Role != observer
	w := sn.World
	if w == "" {
		w = s.World
	}
	if canSee {
		view.Players, e = a.known(id, w, sn)
		if e != nil {
			return nil, e
		}
	} else {
		view.Players = []Player{}
	}
	series, e := a.series(s.ID, w, 3600, 90)
	if e != nil {
		return nil, e
	}
	caps := map[string]string{}
	tested := map[string]bool{}
	rows, e := a.db.Query("SELECT DISTINCT l.kind FROM lines l JOIN orders o ON l.order_id=o.id WHERE o.site=? AND o.world=? AND o.revision=? AND l.state='ok'", id, w, s.Revision)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			tested[k] = true
		}
	}
	rows.Close()
	for k := range up.Permission {
		msg := "尚未试发"
		switch {
		case !q.user.can(k):
			msg = "角色无权"
		case !has(s.Scopes, k) || !s.Has[requiredKey(k)]:
			msg = "未授权"
		case drift || s.World == "" || s.World != sn.World:
			msg = "待核对世界"
		case !sn.GameSupported || !up.Official(k) && !sn.PluginSupported:
			msg = "版本或连接异常"
		case !up.Official(k) && !s.Paired:
			msg = "待配对角色"
		case !up.Official(k) && (sn.Codes["roster"] != up.OK || sn.Count == nil):
			msg = "名单不可用"
		case tested[k]:
			msg = "已有成功回执"
		case s.Demo:
			msg = "模拟可用"
		}
		caps[k] = msg
	}
	out := obj{"snapshot": view, "series": series, "drift": drift, "capabilities": caps}
	if s.Demo {
		out["scenario"] = a.training(s.ID).Fault()
	}
	var pending int
	if canSee {
		a.db.QueryRow("SELECT COUNT(*) FROM lines l JOIN orders o ON o.id=l.order_id WHERE o.site=? AND o.world=? AND l.state='unknown' AND (o.actor=? OR ?)", s.ID, w, q.user.Name, q.user.Role == owner).Scan(&pending)
	}
	out["unresolved"] = pending
	return out, nil
}

type point struct {
	At     int64   `json:"at"`
	Online int     `json:"online"`
	FPS    float64 `json:"fps"`
	Frame  float64 `json:"frame"`
}

func (a *App) series(id, w string, duration int64, limit int) ([]point, error) {
	rows, e := a.db.Query("SELECT at,metrics FROM samples WHERE site=? AND world=? AND at>=? ORDER BY at DESC LIMIT ?", id, w, unix()-duration, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	result := []point{}
	for rows.Next() {
		var t int64
		var raw string
		var m up.Metrics
		if e = rows.Scan(&t, &raw); e != nil {
			return nil, e
		}
		if json.Unmarshal([]byte(raw), &m) == nil && m.FPS != nil && m.Online != nil {
			result = append(result, point{t, *m.Online, *m.FPS, m.FrameTime})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].At < result[j].At })
	return result, rows.Err()
}
