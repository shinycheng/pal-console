package panel

import (
	"encoding/json"
	"math"
	up "palconsole/internal/upstream"
	"sort"
	"strings"
)

func (a *App) inspectScope(q *request, ownerOnly bool) (Server, *snapshot, error) {
	if q.user.Role != owner && (ownerOnly || q.user.Role != operator) {
		return Server{}, nil, forbidden
	}
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return s, nil, e
	}
	snap, e := a.sample(s, false)
	if e != nil {
		return s, nil, e
	}
	if s.World == "" || !s.Paired || a.drift(s.ID) {
		return s, nil, conflict("请先绑定世界并核对角色")
	}
	return s, snap, nil
}
func (a *App) detail(q *request) (any, error) {
	s, snap, e := a.inspectScope(q, false)
	if e != nil {
		return nil, e
	}
	ref, kind := q.PathValue("ref"), q.PathValue("kind")
	if kind == "timeline" {
		rows, e := a.db.Query("SELECT at,event FROM events WHERE site=? AND world=? AND ref IN (?,'') ORDER BY seq DESC LIMIT 100", s.ID, s.World, ref)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		items := []obj{}
		for rows.Next() {
			var at int64
			var event string
			if e = rows.Scan(&at, &event); e != nil {
				return nil, e
			}
			items = append(items, obj{"at": at, "event": event})
		}
		return obj{"timeline": items}, rows.Err()
	}
	if !has([]string{"player", "items", "pals", "techs", "progression"}, kind) || len(ref) != 32 {
		return nil, missing
	}
	tag := strings.Join([]string{"detail", s.ID, s.World, ref, kind}, "/")
	var box []byte
	var at int64
	var cached *up.Detail
	if a.db.QueryRow("SELECT content,sample FROM details WHERE site=? AND world=? AND ref=? AND kind=?", s.ID, s.World, ref, kind).Scan(&box, &at) == nil && box != nil && at > unix()-86400*7 {
		value, e := a.open(tag, box)
		if e != nil {
			return nil, dbFault
		}
		if json.Unmarshal([]byte(value), &cached) != nil {
			return nil, dbFault
		}
	}
	p := snap.find(ref)
	code := up.Off
	canRead := p != nil && p.uid != "" && s.World == snap.World && snap.PluginSupported && snap.Codes["roster"] == up.OK && p.State != "ambiguous" && p.State != "pending" && lenMatches(snap.probe, p) == 1
	if canRead {
		if cached != nil && at >= unix()-20 && q.URL.Query().Get("fresh") != "1" {
			return obj{"data": cached, "at": at, "cached": true}, nil
		}
		if !a.rate.allow("details/"+s.ID, 60, 60) {
			return nil, slowed
		}
		c, e := a.client(s)
		if e != nil {
			return nil, e
		}
		var d up.Detail
		d, code = c.Detail(q.Context(), kind, p.account, p.uid)
		if code == up.OK {
			at = unix()
			if _, e = a.db.Exec("INSERT OR REPLACE INTO details VALUES(?,?,?,?,?,?)", s.ID, s.World, ref, kind, a.seal(tag, encode(d)), at); e != nil {
				return nil, e
			}
			return obj{"data": d, "at": at}, nil
		}
	}
	msg := code.Text()
	if !canRead {
		msg = "角色或来源未就绪"
	}
	return obj{"data": cached, "at": at, "stale": true, "expired": cached == nil && at > 0, "error": msg, "permission": up.DetailPermission[kind]}, nil
}
func lenMatches(probe up.Probe, p *Player) int {
	n := 0
	for _, r := range probe.PluginPlayers {
		if r.UserID == p.account && up.GUID(r.PlayerUID) == p.uid {
			n++
		}
	}
	return n
}

type guildRecord struct {
	Ref   string   `json:"ref"`
	Guild up.Guild `json:"guild"`
}

func (a *App) guilds(q *request) (any, error) {
	s, snap, e := a.inspectScope(q, false)
	if e != nil {
		return nil, e
	}
	if snap.World != s.World || !snap.PluginSupported {
		return nil, conflict("无法核对世界或插件版本")
	}
	c, e := a.client(s)
	if e != nil {
		return nil, e
	}
	data, code := c.Guilds(q.Context())
	if code != up.OK {
		return nil, bad(up.DetailPermission["guilds"] + " · " + code.Text())
	}
	list := []guildRecord{}
	var camps []up.Camp
	ref := q.URL.Query().Get("ref")
	for id, g := range data {
		r := a.ref("guild", s.ID, s.World, id)
		if ref != "" {
			if ref != r {
				continue
			}
			detail, status := c.Guild(q.Context(), id)
			if status != up.OK {
				return nil, bad(up.DetailPermission["guild"] + " · " + status.Text())
			}
			return guildRecord{r, detail}, nil
		}
		list = append(list, guildRecord{r, g})
		camps = append(camps, g.Camps...)
	}
	if ref != "" {
		return nil, missing
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Ref < list[j].Ref })
	calibrated, delta := calibrate(camps)
	positions := []obj{}
	// Only operators who can open this world may request this separate layer.
	// Do not persist a stream of locations or infer offline positions during an outage.
	if snap.Count != nil && snap.Codes["roster"] == up.OK {
		matched := make(map[string]Player)
		for _, player := range snap.Players {
			if player.Ref != "" && (player.Ready || player.State == "offline") {
				matched[player.account] = player
			}
		}
		for _, source := range snap.probe.PluginPlayers {
			player, found := matched[source.UserID]
			point := source.MapLocation
			if !found || player.uid != up.GUID(source.PlayerUID) || point == nil || point.X == nil || point.Y == nil {
				continue
			}
			if !player.Ready && !strings.EqualFold(source.Status, "offline") {
				continue
			}
			positions = append(positions, obj{"name": player.Name, "hint": player.Hint, "ref": player.Ref, "online": player.Ready, "x": *point.X, "y": *point.Y})
		}
	}
	return obj{"list": list, "calibrated": calibrated, "errorUnits": delta, "positions": positions, "rosterAt": snap.At, "at": unix()}, nil
}

// Use only coordinate pairs returned by this world. Reject collinear and duplicate points.
// Interpolate three observations in barycentric coordinates and check independent holdouts.
func calibrate(camps []up.Camp) (bool, float64) {
	xy := func(c up.Camp) (float64, float64) { return *c.World.X, *c.World.Y }
	unique := map[[2]float64]bool{}
	points := []up.Camp{}
	for _, c := range camps {
		if c.World == nil || c.World.X == nil || c.World.Y == nil || c.Map == nil || c.Map.X == nil || c.Map.Y == nil {
			continue
		}
		x, y := xy(c)
		key := [2]float64{x, y}
		if !unique[key] {
			points = append(points, c)
			unique[key] = true
		}
	}
	if len(points) < 5 {
		return false, 0
	}
	sort.Slice(points, func(i, j int) bool { x, y := xy(points[i]); u, v := xy(points[j]); return x < u || x == u && y < v })
	a, b := points[0], points[1]
	x0, y0 := xy(a)
	x1, y1 := xy(b)
	for i := 2; i < len(points); i++ {
		c := points[i]
		x2, y2 := xy(c)
		det := (y1-y2)*(x0-x2) + (x2-x1)*(y0-y2)
		if math.Abs(det) < 1e-6 {
			continue
		}
		worst := 0.0
		for j := 2; j < len(points); j++ {
			if j == i {
				continue
			}
			p := points[j]
			x, y := xy(p)
			u := ((y1-y2)*(x-x2) + (x2-x1)*(y-y2)) / det
			v := ((y2-y0)*(x-x2) + (x0-x2)*(y-y2)) / det
			dx := *a.Map.X*u + *b.Map.X*v + *c.Map.X*(1-u-v) - *p.Map.X
			dy := *a.Map.Y*u + *b.Map.Y*v + *c.Map.Y*(1-u-v) - *p.Map.Y
			worst = math.Max(worst, math.Hypot(dx, dy))
		}
		if math.IsNaN(worst) || math.IsInf(worst, 0) {
			return false, 0
		}
		return worst <= 5, worst
	}
	return false, 0
}

type Ban struct {
	Ref      string `json:"ref"`
	Platform string `json:"platform"`
	Hint     string `json:"hint"`
	At       int64  `json:"at"`
	account  string
}

func (a *App) banList(s Server, c *up.Client) ([]Ban, error) {
	data, code := c.Bans(a.ctx)
	if code != up.OK {
		return nil, bad(up.DetailPermission["bans"] + " · " + code.Text())
	}
	result := []Ban{}
	for _, b := range data {
		platform, suffix := hint(b.UserID)
		result = append(result, Ban{a.ref("ban", s.ID, s.World, b.UserID), platform, suffix, b.BannedBy.Timestamp.UTC, b.UserID})
	}
	return result, nil
}
func (a *App) bans(q *request) (any, error) {
	s, snap, e := a.inspectScope(q, false)
	if e != nil {
		return nil, e
	}
	if snap.World != s.World || !snap.PluginSupported {
		return nil, conflict("无法核对世界或插件版本")
	}
	c, e := a.client(s)
	if e != nil {
		return nil, e
	}
	return a.banList(s, c)
}
