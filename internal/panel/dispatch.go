package panel

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	up "palconsole/internal/upstream"
)

func (a *App) confirm(q *request) (any, error) {
	var v struct {
		Proof                              proof
		Business, Fingerprint, Site, World string
		Acknowledge                        bool
		ConfirmSite                        string
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	o, e := a.authorize(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	if o.Actor != q.user.Name || q.user.Role == observer {
		return nil, forbidden
	}
	if o.Business != v.Business || o.Fingerprint != v.Fingerprint || o.Site != v.Site || o.World != v.World {
		return nil, conflict("申请内容或站点不一致")
	}
	if o.Confirmed != 0 {
		if e := o.receipts(a.db); e != nil {
			return nil, e
		}
		return o, nil
	}
	if o.State != "preview" || o.Expires <= unix() || o.session != q.session.ID {
		return nil, conflict("预览已过期或会话已变化")
	}
	if len(o.Payload.Lines) == 1 && up.Dangerous(o.Payload.Lines[0].Kind) && !v.Acknowledge {
		return nil, conflict("请确认高风险操作及目标")
	}
	if slices.Contains([]string{up.DeleteBase, up.Forget, up.BanIP, up.Settings, up.RCON}, o.Payload.Mode) && v.ConfirmSite != o.Payload.SiteName {
		return nil, conflict("请核对并输入完整的站点名称")
	}
	if o.Payload.Repeat && !v.Acknowledge {
		return nil, conflict("最近已发放相同内容，请复核")
	}
	if e = a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	s, e := a.getSite(q, o.Site)
	if e != nil {
		return nil, e
	}
	if e = currentPolicy(a.db, o, true); e != nil {
		return nil, e
	}
	snap, e := a.sample(s, true)
	if e != nil {
		return nil, e
	}
	if e = checkPolicy(s, q.user, o.Payload, snap); e != nil {
		return nil, e
	}
	var refs []string
	for _, target := range o.Payload.Targets {
		if target.Ref != "server" {
			refs = append(refs, target.Ref)
		}
	}
	if e = a.validateContext(q.Context(), s, o.Payload.Lines[0]); e != nil {
		return nil, e
	}
	actual, e := a.targets(s, snap, refs, o.Payload.Lines[0])
	if e != nil || encode(actual) != encode(o.Payload.Targets) {
		_, _ = a.db.Exec("UPDATE orders SET state='expired' WHERE id=? AND state='preview'", o.ID)
		return nil, conflict("名单、昵称或在线状态已改变，请重新预览实际数量")
	}
	a.policy.RLock()
	defer a.policy.RUnlock()
	e = a.tx(func(tx *sql.Tx) error {
		current, e := byOrder(tx, o.ID)
		if e != nil {
			return e
		}
		if current.Confirmed != 0 {
			o = current
			return nil
		}
		if current.State != "preview" || current.Expires <= unix() {
			return conflict("预览已经失效")
		}
		if e = currentPolicy(tx, o, true); e != nil {
			return e
		}
		if e = validateResources(tx, s, &o.Payload, false); e != nil {
			return e
		}
		n, e := duplicates(tx, o)
		if e != nil {
			return e
		}
		if n > 0 && (!v.Acknowledge || !o.Payload.Repeat) {
			return conflict("预览后出现相同的发放，请核对历史并重新预览")
		}
		now := unix()
		if e = quotas(tx, s, o.Actor, o.Payload, now); e != nil {
			return e
		}
		if !changed(tx.Exec("UPDATE orders SET state='running',confirmed=? WHERE id=? AND state='preview' AND confirmed=0", now, o.ID)) {
			return conflict("已处理，请查询原单")
		}
		o.State = "running"
		o.Confirmed = now
		if e = reserve(tx, o); e != nil {
			return e
		}
		if e = saveRecent(tx, o); e != nil {
			return e
		}
		return audit(tx, o.Actor, s.ID, "confirm", o.ID, "reserved")
	})
	if e != nil {
		return nil, e
	}
	if e = o.receipts(a.db); e != nil {
		return nil, e
	}
	return o, nil
}
func saveRecent(tx *sql.Tx, o Order) error {
	var recent []string
	var raw string
	if tx.QueryRow("SELECT recent FROM prefs WHERE actor=?", o.Actor).Scan(&raw) == nil {
		_ = json.Unmarshal([]byte(raw), &recent)
	}
	for _, l := range o.Payload.Lines {
		if l.ID == "" || !up.Reward(l.Kind) {
			continue
		}
		k := l.Kind + "/" + l.ID
		if i := slices.Index(recent, k); i >= 0 {
			recent = slices.Delete(recent, i, i+1)
		}
		recent = append([]string{k}, recent...)
	}
	if len(recent) == 0 {
		return nil
	}
	_, e := tx.Exec("INSERT INTO prefs VALUES(?,'[]',?) ON CONFLICT(actor) DO UPDATE SET recent=excluded.recent", o.Actor, encode(recent[:min(20, len(recent))]))
	return e
}
func (a *App) loop() {
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	var sampled, planned, cleaned int64
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-tick.C:
		}
		if a.blocked.Load() {
			continue
		}
		a.startWorkers()
		now := unix()
		if now-sampled >= 8 {
			sampled = now
			a.collect()
		}
		if now-planned >= 5 {
			planned = now
			a.runPlans(now)
		}
		if now-cleaned >= 60 {
			a.expirePaused()
			cleaned = now
			a.cleanup()
		}
	}
}
func (a *App) collect() {
	servers, e := a.servers()
	if e != nil {
		return
	}
	for _, s := range servers {
		if !s.Active || !s.Demo && a.cfg.DemoOnly {
			continue
		}
		if c := a.cached(s.ID); c != nil {
			delay := int64(80)
			if seen, ok := a.busy.Load(s.ID); ok && unix()-seen.(int64) < 45 {
				delay = c.delay
			}
			if unix()-c.At < delay {
				continue
			}
		}
		id := "collect/" + s.ID
		if _, exists := a.workers.LoadOrStore(id, true); exists {
			continue
		}
		a.wg.Add(1)
		go func() { defer a.wg.Done(); defer a.workers.Delete(id); _, _ = a.sample(s, true) }()
	}
}
func (a *App) startWorkers() {
	rows, e := a.db.Query("SELECT DISTINCT site FROM orders WHERE state='running'")
	if e != nil {
		return
	}
	var sites []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			sites = append(sites, id)
		}
	}
	rows.Close()
	for _, id := range sites {
		if _, exists := a.workers.LoadOrStore(id, true); exists {
			continue
		}
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			defer a.workers.Delete(id)
			for a.ctx.Err() == nil {
				if !a.dispatch(id) {
					return
				}
				select {
				case <-time.After(175 * time.Millisecond):
				case <-a.ctx.Done():
					return
				}
			}
		}()
	}
}

// dispatch processes one receipt. All preflight errors occur before the durable
// sending transition. No branch can take a sending/unknown row back to queued.
func (a *App) dispatch(site string) bool {
	if !a.healthy() {
		return false
	}
	lock := a.siteLock("send/" + site)
	lock.Lock()
	defer lock.Unlock()
	o, e := scanOrder(a.db.QueryRow(orderSQL+" WHERE site=? AND state='running' ORDER BY confirmed,rowid LIMIT 1", site))
	if e != nil {
		return false
	}
	var id, ref, raw string
	e = a.db.QueryRow("SELECT id,ref,detail FROM lines WHERE order_id=? AND state='queued' ORDER BY pos LIMIT 1", o.ID).Scan(&id, &ref, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		_, _ = a.db.Exec("UPDATE orders SET state='closed' WHERE id=? AND state='running' AND NOT EXISTS(SELECT 1 FROM lines WHERE order_id=? AND state='sending')", o.ID, o.ID)
		return false
	}
	if e != nil {
		return false
	}
	var line up.Line
	if json.Unmarshal([]byte(raw), &line) != nil {
		return a.stopOrder(o, "账本明细异常")
	}
	if currentPolicy(a.db, o, false) != nil {
		return a.stopOrder(o, "权限、站点或世界已变化")
	}
	if o.Confirmed+1800 < unix() {
		return a.stopOrder(o, "执行窗口已过期")
	}
	s, e := serverBy(a.db, site)
	if e != nil {
		return a.stopOrder(o, "站点不可用")
	}
	u, e := userBy(a.db, o.Actor)
	if e != nil {
		return a.stopOrder(o, "账号不可用")
	}
	sn, e := a.sample(s, true)
	if a.drift(s.ID) {
		return a.stopOrder(o, "世界发生变化")
	}
	if e != nil || checkPolicy(s, u, o.Payload, sn) != nil {
		_ = a.tx(func(tx *sql.Tx) error {
			if !changed(tx.Exec("UPDATE orders SET state='paused' WHERE id=? AND state='running'", o.ID)) {
				return conflict("状态已变化")
			}
			if _, e := tx.Exec("UPDATE lines SET reason='连接或版本异常，已暂停' WHERE order_id=? AND state='queued'", o.ID); e != nil {
				return e
			}
			return audit(tx, o.Actor, o.Site, "pause", o.ID, "preflight")
		})
		return false
	}
	var refs []string
	if ref != "server" {
		refs = []string{ref}
	}
	if e = a.validateContext(a.ctx, s, line); e != nil {
		return a.stopOrder(o, "操作对象或授权已经变化")
	}
	targets, e := a.targets(s, sn, refs, line)
	if e != nil || len(targets) != 1 || targets[0].Skip {
		return a.complete(o, id, "queued", up.Result{State: "skipped", Reason: "目标离线或身份无法确认"})
	}
	target := targets[0]
	if guardUnresolved(a.db, s, Payload{Targets: targets, Lines: []up.Line{line}}) != nil {
		return a.stopOrder(o, "同一目标出现待核实回执，剩余项未发送")
	}
	saved := false
	for _, t := range o.Payload.Targets {
		if t.Ref == ref && t.Name == target.Name && t.Hint == target.Hint && !t.Skip {
			saved = true
		}
	}
	if !saved {
		return a.complete(o, id, "queued", up.Result{State: "skipped", Reason: "目标信息已改变"})
	}
	c, e := a.client(s)
	if e != nil {
		return a.stopOrder(o, "凭据无法读取")
	}
	a.policy.RLock()
	defer a.policy.RUnlock()
	// Hold the policy read lock through the request. Revocation/pausing is a barrier
	// for the next line and never launches a second copy of the current one.
	e = a.tx(func(tx *sql.Tx) error {
		if e := currentPolicy(tx, o, false); e != nil {
			return e
		}
		if e := validateResources(tx, s, &o.Payload, false); e != nil {
			return e
		}
		if !changed(tx.Exec(`UPDATE lines SET state='sending',sent=?,reason='已登记发送中'
   WHERE id=? AND state='queued' AND order_id=? AND EXISTS(SELECT 1 FROM orders WHERE id=? AND state='running')
   AND NOT EXISTS(SELECT 1 FROM lines x JOIN orders b ON x.order_id=b.id WHERE b.site=? AND x.state='sending')`, unix(), id, o.ID, o.ID, s.ID)) {
			return conflict("状态已变化")
		}
		return audit(tx, o.Actor, o.Site, "send", id, "sending")
	})
	if e != nil {
		// A policy or template change invalidates remaining work. A failed write
		// leaves the ledger untouched and cannot result in a network request.
		if currentPolicy(a.db, o, false) != nil || validateResources(a.db, s, &o.Payload, false) != nil {
			return a.stopOrder(o, "授权、模板或礼包已变更")
		}
		return false
	}
	if !a.healthy() {
		return false
	}
	r := a.executeLine(s, c, target.account, line)
	if r.State == "ok" && up.Official(line.Kind) {
		r.Reason = "原版接口已接受请求"
	}
	if r.State == "ok" && up.Moderation(line.Kind) {
		r.Reason = a.verifyModeration(s, c, line.Kind, target.account)
	}
	if !a.complete(o, id, "sending", r) {
		return false
	}
	if r.State == "unknown" {
		return false
	}
	return true
}
func (a *App) verifyModeration(s Server, c *up.Client, kind, user string) string {
	uncertain := "上游已确认，名单变化尚未核实"
	if kind == up.Kick {
		p := c.Probe(a.ctx)
		if p.Info.World != s.World || p.Codes["players"] != up.OK {
			return uncertain
		}
		for _, g := range p.GamePlayers {
			if g.UserID == user {
				return uncertain
			}
		}
		return "回执已确认，目标已离线"
	}
	list, code := c.Bans(a.ctx)
	if code != up.OK {
		return uncertain
	}
	present := false
	for _, b := range list {
		if b.UserID == user {
			present = true
		}
	}
	if present == (kind == up.Ban) {
		return "回执与封禁名单一致"
	}
	return uncertain
}
func (a *App) complete(o Order, id, previous string, r up.Result) bool {
	e := a.tx(func(tx *sql.Tx) error {
		if !changed(tx.Exec("UPDATE lines SET state=?,reason=?,completed=? WHERE id=? AND state=?", r.State, r.Reason, unix(), id, previous)) {
			return dbFault
		}
		next := "running"
		if r.State == "unknown" {
			next = "paused"
		}
		if _, e := tx.Exec(`UPDATE orders SET state=CASE WHEN EXISTS(SELECT 1 FROM lines WHERE order_id=? AND state IN ('queued','sending')) THEN ? ELSE 'closed' END WHERE id=? AND state='running'`, o.ID, next, o.ID); e != nil {
			return e
		}
		return audit(tx, o.Actor, o.Site, "receipt", id, r.State)
	})
	if e != nil {
		// The durable sending record will block the site until restart or reconciliation.
		a.blocked.Store(true)
		return false
	}
	return true
}
func (a *App) stopOrder(o Order, reason string) bool {
	_ = a.tx(func(tx *sql.Tx) error {
		if !changed(tx.Exec("UPDATE orders SET state='closed' WHERE id=? AND state='running'", o.ID)) {
			return conflict("状态已改变")
		}
		if _, e := tx.Exec("UPDATE lines SET state='skipped',reason=?,completed=? WHERE order_id=? AND state='queued'", reason, unix(), o.ID); e != nil {
			return e
		}
		return audit(tx, o.Actor, o.Site, "stop", o.ID, reason)
	})
	return false
}
func (a *App) control(q *request) (any, error) {
	var v struct {
		Site, World                       string
		Action, LineID, Outcome, Evidence string
		Proof                             proof
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	o, e := a.authorize(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	if o.Site != v.Site || o.World != v.World {
		return nil, conflict("站点或世界不匹配")
	}
	if o.Confirmed == 0 {
		return nil, conflict("尚未确认")
	}
	if v.Action == "review" || v.Action == "resume" {
		if v.Action == "review" && q.user.Role != owner {
			return nil, forbidden
		}
		if e = a.verify(q, v.Proof); e != nil {
			return nil, e
		}
	}
	a.policy.Lock()
	defer a.policy.Unlock()
	e = a.tx(func(tx *sql.Tx) error {
		current, e := userBy(tx, q.user.Name)
		if e != nil || !current.Active || current.Revision != q.user.Revision || !allowedOrder(current, o) {
			return forbidden
		}
		for _, l := range o.Payload.Lines {
			if !current.can(l.Kind) {
				return forbidden
			}
		}
		switch v.Action {
		case "pause":
			if !changed(tx.Exec("UPDATE orders SET state='paused' WHERE id=? AND state='running'", o.ID)) {
				return conflict("当前操作单不能暂停")
			}
		case "cancel":
			if !changed(tx.Exec("UPDATE orders SET state='closed' WHERE id=? AND state IN ('running','paused')", o.ID)) {
				return conflict("操作已经结束")
			}
			if _, err := tx.Exec("UPDATE lines SET state='skipped',reason='手动取消未发送项',completed=? WHERE order_id=? AND state='queued'", unix(), o.ID); err != nil {
				return err
			}
		case "resume":
			if o.Confirmed+1800 < unix() {
				return conflict("执行窗口已过期，请取消剩余项")
			}
			s, e := serverBy(tx, o.Site)
			if e != nil {
				return e
			}
			if e = validateResources(tx, s, &o.Payload, false); e != nil {
				return e
			}
			if e = guardUnresolved(tx, s, o.Payload); e != nil {
				return e
			}
			if e := currentPolicy(tx, o, false); e != nil {
				return e
			}
			if !changed(tx.Exec("UPDATE orders SET state='running' WHERE id=? AND state='paused' AND NOT EXISTS(SELECT 1 FROM lines WHERE order_id=? AND state IN ('unknown','sending'))", o.ID, o.ID)) {
				return conflict("请先核实未知回执或检查操作单状态")
			}
		case "review":
			if v.Outcome != "ok" && v.Outcome != "rejected" || len([]rune(strings.TrimSpace(v.Evidence))) < 5 || up.Clean(v.Evidence, 240) != v.Evidence {
				return bad("请填写 5 至 240 字的核对证据及结论，不要包含密钥、IP 或聊天内容")
			}
			if !changed(tx.Exec("UPDATE lines SET state=?,reason='服主人工核实',evidence=?,completed=? WHERE id=? AND order_id=? AND state='unknown'", v.Outcome, v.Evidence, unix(), v.LineID, o.ID)) {
				return conflict("该回执已处理或状态不允许核实")
			}
			return audit(tx, q.user.Name, o.Site, "review", v.LineID, v.Outcome)
		default:
			return bad("不支持的控制动作")
		}
		return audit(tx, q.user.Name, o.Site, v.Action, o.ID, "ok")
	})
	return obj{"ok": true}, e
}

func (a *App) expirePaused() {
	_ = a.tx(func(tx *sql.Tx) error {
		deadline := unix() - 1800
		if _, e := tx.Exec(`UPDATE lines SET state='skipped',reason='暂停超时，未发送',completed=? WHERE state='queued'
    AND order_id IN (SELECT id FROM orders WHERE state='paused' AND confirmed<?)`, unix(), deadline); e != nil {
			return e
		}
		_, e := tx.Exec("UPDATE orders SET state='closed' WHERE state='paused' AND confirmed<?", deadline)
		return e
	})
}
