package panel

import (
	"database/sql"
	"encoding/json"
	up "palconsole/internal/upstream"
	"strings"
	"time"
)

type readToken struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Scopes  []string `json:"scopes"`
	Expires int64    `json:"expires"`
	Revoked bool     `json:"revoked"`
}

func (a *App) extraRoutes() {
	a.on("POST /app/servers/{id}/tokens", "owner", a.writeToken)
	a.on("GET /app/servers/{id}/tokens", "owner", a.listTokens)
	a.on("GET /app/servers/{id}/plans", "owner", a.plans)
	a.on("POST /app/servers/{id}/plans", "owner", a.changePlan)
	if a.cfg.AllowAPI {
		a.on("GET /v1/servers/{id}/status", "open", a.external)
		a.on("GET /v1/servers/{id}/metrics", "open", a.external)
	}
	a.on("GET /public/{id}", "open", a.public)
}
func (a *App) listTokens(q *request) (any, error) {
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	rows, e := a.db.Query("SELECT id,label,scopes,expires,revoked FROM tokens WHERE site=? AND world=? ORDER BY rowid DESC LIMIT 150", s.ID, s.World)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	result := []readToken{}
	for rows.Next() {
		var t readToken
		var raw string
		if rows.Scan(&t.ID, &t.Label, &raw, &t.Expires, &t.Revoked) != nil || json.Unmarshal([]byte(raw), &t.Scopes) != nil {
			return nil, dbFault
		}
		result = append(result, t)
	}
	return result, rows.Err()
}
func (a *App) writeToken(q *request) (any, error) {
	var v struct {
		ID, Label string
		Scopes    []string
		Days      int
		Proof     proof
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	if e = a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	if v.ID != "" {
		if !changed(a.db.Exec("UPDATE tokens SET revoked=1 WHERE id=? AND site=? AND revoked=0", v.ID, s.ID)) {
			return nil, missing
		}
		return obj{"ok": true}, audit(a.db, q.user.Name, s.ID, "token", v.ID, "revoked")
	}
	if !a.cfg.AllowAPI || s.World == "" || !s.Active || a.drift(s.ID) {
		return nil, conflict("请先启用只读 API 并绑定世界")
	}
	if v.Label == "" || up.Clean(v.Label, 40) != v.Label || v.Days < 1 || v.Days > 365 || len(v.Scopes) < 1 || len(v.Scopes) > 2 {
		return nil, bad("请填写调用方、有效天数（1 至 365）及范围")
	}
	for _, k := range v.Scopes {
		if k != "status" && k != "metrics" {
			return nil, bad("仅可授予状态或指标读取权限")
		}
	}
	raw := "pcr_" + token(32)
	id := hexToken(12)
	e = a.tx(func(tx *sql.Tx) error {
		if _, e = tx.Exec("INSERT INTO tokens VALUES(?,?,?,?,?,?,?,0)", id, digest(raw), s.ID, s.World, v.Label, encode(v.Scopes), unix()+int64(v.Days)*86400); e != nil {
			return e
		}
		return audit(tx, q.user.Name, s.ID, "token", id, "issued")
	})
	return obj{"token": raw, "id": id}, e
}
func (a *App) external(q *request) (any, error) {
	raw, ok := strings.CutPrefix(q.Header.Get("Authorization"), "Bearer pcr_")
	if !ok || len(raw) != 43 {
		return nil, needLogin
	}
	var site, w, scopes, id string
	e := a.db.QueryRow("SELECT id,site,world,scopes FROM tokens WHERE hash=? AND expires>? AND revoked=0", digest("pcr_"+raw), unix()).Scan(&id, &site, &w, &scopes)
	if e != nil {
		return nil, needLogin
	}
	if !a.tokenRate.allow("read/"+id, 60, 60) {
		return nil, slowed
	}
	part := "status"
	if strings.HasSuffix(q.URL.Path, "/metrics") {
		part = "metrics"
	}
	var claims []string
	if json.Unmarshal([]byte(scopes), &claims) != nil || site != q.PathValue("id") || !has(claims, part) {
		audit(a.db, "token", site, part, id, "denied")
		return nil, forbidden
	}
	s, e := serverBy(a.db, site)
	if e != nil || !s.Active || s.World != w || w == "" || a.drift(site) {
		return nil, forbidden
	}
	if e = a.auditRead(site, part, id); e != nil {
		return nil, e
	}
	if part == "metrics" {
		minutes := positive(q.URL.Query().Get("minutes"), 60, 1440)
		series, e := a.series(site, w, int64(minutes)*60, 6000)
		if e != nil {
			return nil, e
		}
		var fps, total float64
		var peak int
		var last int64
		for _, pt := range series {
			total += float64(pt.Online)
			fps += pt.FPS
			peak = max(peak, pt.Online)
			last = pt.At
		}
		out := obj{"minutes": minutes, "samples": len(series), "at": last, "stale": unix()-last > 180}
		if len(series) > 0 {
			out["averageOnline"] = total / float64(len(series))
			out["averageFPS"] = fps / float64(len(series))
			out["peakOnline"] = peak
		}
		return out, nil
	}
	snap := a.cached(s.ID)
	if snap == nil || snap.World != w || snap.Revision != s.Revision {
		return obj{"stale": true, "at": 0}, nil
	}
	return obj{"name": s.Name, "at": snap.At, "stale": unix()-snap.At > 180 || snap.Count == nil || snap.Metrics.Capacity == nil, "online": snap.Count, "capacity": snap.Metrics.Capacity, "fps": snap.Metrics.FPS}, nil
}
func (a *App) public(q *request) (any, error) {
	if !a.guestRate.allow("public/"+q.peer, 90, 60) {
		return nil, slowed
	}
	s, e := serverBy(a.db, q.PathValue("id"))
	if e != nil || !s.Active || !s.Public || s.World == "" || a.drift(s.ID) {
		return nil, missing
	}
	out := obj{"name": s.Name, "bulletin": s.Bulletin, "at": 0, "stale": true}
	c := a.cached(s.ID)
	if c != nil && c.Revision == s.Revision && c.World == s.World {
		out["stale"] = time.Now().Unix()-c.At > 180 || c.Count == nil
		out["online"] = c.Count
		out["capacity"] = c.Metrics.Capacity
		out["at"] = c.At
	}
	return out, nil
}

// Record the first successful read for each token + scope in a minute.
// Authentication, authorization and denial audit still run on every request.
func (a *App) auditRead(site, part, id string) error {
	key := id + "/" + part
	a.readLogMu.Lock()
	defer a.readLogMu.Unlock()
	now := unix()
	if a.lastRead == nil {
		a.lastRead = make(map[string]int64)
	}
	if last, ok := a.lastRead[key]; ok && now >= last && now-last < 60 {
		return nil
	}
	if err := audit(a.db, "token", site, part, id, "read"); err != nil {
		return err
	}
	if len(a.lastRead) >= 2048 {
		for k, at := range a.lastRead {
			if at <= now-60 {
				delete(a.lastRead, k)
			}
		}
	}
	a.lastRead[key] = now
	return nil
}
