package panel

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"palconsole/internal/catalog"
	up "palconsole/internal/upstream"
	"time"
)

type Plan struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Zone    string `json:"zone"`
	Clock   string `json:"clock"`
	Until   int64  `json:"until"`
	Next    int64  `json:"next"`
	Enabled bool   `json:"enabled"`
	Last    string `json:"last"`
}

func nextOccurrence(p Plan, after int64) (int64, error) {
	loc, e := time.LoadLocation(p.Zone)
	if e != nil || p.Zone == "" || p.Zone == "Local" {
		return 0, bad("请输入有效的 IANA 时区")
	}
	day := time.Unix(after, 0).In(loc)
	for i := 0; i < 4; i++ {
		key := day.AddDate(0, 0, i).Format("2006-01-02") + " " + p.Clock
		slot, err := time.ParseInLocation("2006-01-02 15:04", key, loc)
		if err != nil {
			return 0, bad("时间应为 24 小时制 HH:MM")
		}
		if slot.Format("2006-01-02 15:04") == key && slot.Unix() > after {
			return slot.Unix(), nil
		}
	}
	return 0, bad("时区暂时无法解析")
}
func (a *App) plans(q *request) (any, error) {
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	rows, e := a.db.Query("SELECT settings,next,enabled,last FROM plans WHERE site=? AND world=? ORDER BY next", s.ID, s.World)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Plan{}
	for rows.Next() {
		var p Plan
		var raw, msg string
		var next int64
		var on bool
		if rows.Scan(&raw, &next, &on, &msg) != nil || json.Unmarshal([]byte(raw), &p) != nil {
			return nil, dbFault
		}
		p.Enabled = on
		p.Next = next
		p.Last = msg
		out = append(out, p)
	}
	return out, rows.Err()
}
func (a *App) changePlan(q *request) (any, error) {
	if q.user.Role != owner {
		return nil, forbidden
	}
	var v struct {
		Plan    Plan
		Proof   proof
		Preview bool
		World   string
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	p := v.Plan
	if v.World != s.World || s.World == "" {
		return nil, conflict("世界不匹配")
	}
	if p.ID != "" && !p.Enabled {
		if e := a.verify(q, v.Proof); e != nil {
			return nil, e
		}
		if !changed(a.db.Exec("UPDATE plans SET enabled=0 WHERE site=? AND world=? AND id=?", s.ID, s.World, p.ID)) {
			return nil, missing
		}
		return obj{"ok": true}, audit(a.db, q.user.Name, s.ID, "plan", p.ID, "paused")
	}
	if !s.Active || !up.Official(p.Kind) || !q.user.can(p.Kind) || !has(s.Scopes, p.Kind) || a.drift(s.ID) {
		return nil, forbidden
	}
	if _, e = validateLine(a.db, s, up.Line{Kind: p.Kind, Amount: 1, Text: p.Text}); e != nil {
		return nil, e
	}
	next, e := nextOccurrence(p, unix())
	if e != nil {
		return nil, e
	}
	if p.Until < next || p.Until > unix()+366*86400 {
		return nil, bad("截止时间须覆盖下次执行且不超过一年")
	}
	p.Next = next
	p.Last = ""
	p.Enabled = true
	if v.Preview {
		return p, nil
	}
	if e = a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	if p.ID == "" {
		p.ID = hexToken(12)
	}
	e = a.tx(func(tx *sql.Tx) error {
		if !changed(tx.Exec(`INSERT INTO plans VALUES(?,?,?,?,?,?,?,?,1,'')
   ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,user_rev=excluded.user_rev,settings=excluded.settings,next=excluded.next,enabled=1
   WHERE site=excluded.site AND world=excluded.world AND actor=excluded.actor`, p.ID, s.ID, s.World, q.user.Name, s.Revision, q.user.Revision, encode(p), next)) {
			return conflict("计划状态已变化")
		}
		return audit(tx, q.user.Name, s.ID, "plan", p.ID, "enabled")
	})
	return p, e
}

type task struct {
	site, world, user string
	rev, userRev      int
	plan              Plan
}

func (a *App) runPlans(now int64) {
	rows, e := a.db.Query("SELECT site,world,actor,revision,user_rev,settings,next FROM plans WHERE enabled=1 AND next<=? LIMIT 50", now)
	if e != nil {
		return
	}
	var list []task
	for rows.Next() {
		var t task
		var raw string
		var next int64
		if rows.Scan(&t.site, &t.world, &t.user, &t.rev, &t.userRev, &raw, &next) == nil && json.Unmarshal([]byte(raw), &t.plan) == nil {
			t.plan.Next = next
			list = append(list, t)
		}
	}
	rows.Close()
	for _, t := range list {
		a.fire(t, now)
	}
}
func (a *App) fire(t task, now int64) {
	p := t.plan
	next, e := nextOccurrence(p, now)
	keep := e == nil && next <= p.Until
	key := fmt.Sprintf("plan_%s_%d", p.ID, p.Next)
	s, e := serverBy(a.db, t.site)
	if e != nil {
		return
	}
	line := up.Line{Kind: p.Kind, Text: p.Text, Amount: 1}
	payload := Payload{SiteName: s.Name, Targets: []Target{{Ref: "server", Name: s.Name}}, Lines: []up.Line{line}, Totals: []int{1}, Mode: p.Kind, Demo: s.Demo, Catalog: catalog.Version}
	o := Order{ID: hexToken(16), Site: t.site, World: t.world, Actor: t.user, Business: key, Revision: t.rev, UserRev: t.userRev, Created: now, Confirmed: now, Expires: now, State: "running", Payload: payload, Fingerprint: digestPayload(payload), signature: digest(key)}
	_ = a.tx(func(tx *sql.Tx) error {
		result := "已创建请求"
		if !up.Official(p.Kind) || p.Until < p.Next || now-p.Next > 30 {
			result = "已跳过过期时间点"
		} else if s.Revision != t.rev || currentPolicy(tx, o, false) != nil || validateResources(tx, s, &payload, false) != nil {
			result = "授权或站点变化，已暂停"
			keep = false
		} else if quotas(tx, s, t.user, payload, now) != nil {
			result = "额度不足，已跳过"
		} else {
			if e := insertOrder(tx, o); e != nil {
				return e
			}
			if e := reserve(tx, o); e != nil {
				return e
			}
		}
		if !changed(tx.Exec("UPDATE plans SET next=?,enabled=?,last=? WHERE id=? AND next=? AND enabled=1", next, keep, result, p.ID, p.Next)) {
			return conflict("该时间点已处理")
		}
		return audit(tx, t.user, t.site, "plan", p.ID, result)
	})
}
