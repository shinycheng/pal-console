package panel

import (
	"strconv"
	"strings"
)

func (a *App) actionRoutes() {
	a.on("POST /app/grants/preview", "user", a.preview)
	a.on("POST /app/grants/{id}/confirm", "user", a.confirm)
	a.on("GET /app/grants/{id}", "user", func(q *request) (any, error) {
		o, e := a.authorize(q, q.PathValue("id"))
		if e != nil {
			return nil, e
		}
		if e = o.receipts(a.db); e != nil {
			return nil, e
		}
		return o, nil
	})
	a.on("POST /app/grants/{id}/control", "user", a.control)
	a.on("GET /app/grants", "user", a.history)
	a.on("GET /app/audit", "owner", a.auditList)
	a.on("GET /app/servers/{id}/quota", "user", a.quotaView)
}
func (a *App) history(q *request) (any, error) {
	p := q.URL.Query()
	s, e := a.getSite(q, p.Get("site"))
	if e != nil {
		return nil, e
	}
	if q.user.Role == observer {
		return nil, forbidden
	}
	parts := []string{"site=?", "confirmed>0"}
	args := []any{s.ID}
	add := func(condition string, value any) { parts = append(parts, condition); args = append(args, value) }
	if q.user.Role != owner {
		add("actor=?", q.user.Name)
		add("world=?", s.World)
	}
	if w := p.Get("world"); w != "" {
		add("world=?", w)
	}
	if actor := p.Get("actor"); actor != "" {
		add("actor=?", actor)
	}
	if ref := p.Get("ref"); ref != "" {
		if len(ref) == 6 {
			add("EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND substr(ref,-6)=?)", strings.ToLower(ref))
		} else {
			add("EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND ref=?)", ref)
		}
	}
	if name := p.Get("player"); name != "" {
		add("EXISTS(SELECT 1 FROM json_each(orders.payload,'$.targets') WHERE instr(json_extract(value,'$.name'),?)>0)", name)
	}
	if b := p.Get("bundle"); b != "" {
		add("json_extract(payload,'$.bundle')=?", b)
	}
	if v := p.Get("version"); v != "" {
		add("json_extract(payload,'$.version')=?", positive(v, 0, 100000))
	}
	if id := p.Get("business"); id != "" {
		add("business=?", id)
	}
	if lo, _ := strconv.ParseInt(p.Get("from"), 10, 64); lo > 0 {
		add("confirmed>=?", lo)
	}
	if hi, _ := strconv.ParseInt(p.Get("to"), 10, 64); hi > 0 {
		add("confirmed<=?", hi)
	}
	if state := p.Get("state"); state != "" {
		switch state {
		case "unknown":
			parts = append(parts, "EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state='unknown')")
		case "ok", "skipped", "rejected":
			parts = append(parts, "state='closed' AND NOT EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state IN ('unknown','sending'))")
			if state == "ok" {
				parts = append(parts, "NOT EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state!='ok')")
			} else if state == "skipped" {
				parts = append(parts, "NOT EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state!='skipped')")
			} else {
				parts = append(parts, "NOT EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state='ok') AND EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state='rejected')")
			}
		case "running", "paused", "closed":
			add("state=?", state)
		case "partial":
			parts = append(parts, "state='closed' AND EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state='ok') AND EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state IN ('skipped','rejected')) AND NOT EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state='unknown')")
		default:
			add("EXISTS(SELECT 1 FROM lines WHERE order_id=orders.id AND state=?)", state)
		}
	}
	args = append(args, positive(p.Get("limit"), 40, 100), positive(p.Get("offset"), 0, 1000000))
	rows, e := a.db.Query(orderSQL+" WHERE "+strings.Join(parts, " AND ")+" ORDER BY confirmed DESC,rowid DESC LIMIT ? OFFSET ?", args...)
	if e != nil {
		return nil, e
	}
	list := []Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, o)
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, dbFault
	}
	for i := range list {
		if e = list[i].receipts(a.db); e != nil {
			return nil, e
		}
		list[i].Receipts = nil
	}
	return list, nil
}
func (a *App) auditList(q *request) (any, error) {
	p := q.URL.Query()
	site := p.Get("site")
	rows, e := a.db.Query("SELECT at,actor,action,target,result,site FROM audit WHERE site=? OR ?='' ORDER BY seq DESC LIMIT 150 OFFSET ?", site, site, positive(p.Get("offset"), 0, 1000000))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []obj{}
	for rows.Next() {
		var at int64
		var actor, action, target, result, id string
		if rows.Scan(&at, &actor, &action, &target, &result, &id) != nil {
			return nil, dbFault
		}
		out = append(out, obj{"at": at, "actor": actor, "action": action, "target": target, "result": result, "site": id})
	}
	return out, rows.Err()
}
func (a *App) quotaView(q *request) (any, error) {
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	if q.user.Role == observer {
		return nil, forbidden
	}
	rows, e := a.db.Query(budgetCTE+`SELECT kind,SUM(amount),SUM(CASE WHEN actor=? THEN amount ELSE 0 END) FROM billed GROUP BY kind`, s.ID, s.World, unix()/86400*86400, q.user.Name)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := obj{}
	for rows.Next() {
		var k string
		var site, user int
		if rows.Scan(&k, &site, &user) != nil {
			return nil, dbFault
		}
		if q.user.can(k) {
			out[k] = obj{"site": site, "actor": user}
		}
	}
	return out, rows.Err()
}
