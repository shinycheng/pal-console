package panel

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"palconsole/internal/ops"
	up "palconsole/internal/upstream"
	"sort"
	"strings"
)

func guardGame() string {
	if os.Getenv("PAL_GUARD_SOCKET") == "" {
		return ""
	}
	n, e := up.Normalize(os.Getenv("PAL_GUARD_GAME"), up.GameRoot)
	if e != nil {
		return ""
	}
	return n
}
func localAllowed(s Server) bool { return s.Game != "" && s.Game == guardGame() && s.Plugin != "" }
func fullOwner(s *Server) {
	limits := defaultLimits()
	if s.Limits == nil {
		s.Limits = limits
	}
	s.Scopes = nil
	for k, d := range limits {
		if !s.Limits[k].valid() {
			s.Limits[k] = d
		}
		if s.Has[requiredKey(k)] {
			s.Scopes = append(s.Scopes, k)
		}
	}
	sort.Strings(s.Scopes)
}
func localTargets(s Server, sn *snapshot, refs []string, j ops.Job) ([]Target, error) {
	spec, ok := ops.Find(j.Name)
	if !ok || spec.Query {
		return nil, bad("不支持此操作")
	}
	if spec.Target == "" {
		if len(refs) != 0 {
			return nil, bad("此命令不能指定玩家")
		}
		return []Target{{Ref: "server", Name: s.Name}}, nil
	}
	if len(refs) != 1 {
		return nil, bad("请指定一名玩家")
	}
	p := sn.find(refs[0])
	if p == nil || p.Ref == "" || !p.Ready && !(spec.Target == "known" && p.State == "offline") {
		return nil, conflict("请重新核对玩家身份和在线状态")
	}
	if _, _, e := ops.Build(j, p.account); e != nil {
		return nil, bad(e.Error())
	}
	return []Target{{Ref: p.Ref, Name: p.Name, Hint: p.Platform + " " + p.Hint, account: p.account}}, nil
}
func (a *App) prepareExtra(q *request, s Server, v *Draft) error {
	for _, l := range v.Lines {
		if l.Vault != "" || l.SealID != "" {
			return bad("不能指定内部存储字段")
		}
	}
	if len(v.Lines) != 1 || v.Bundle != "" {
		if v.Private != nil {
			return bad("管理请求不能与奖励混用")
		}
		return nil
	}
	l := &v.Lines[0]
	if !up.Local(l.Kind) && l.Kind != up.BanIP && l.Kind != up.UnbanIP {
		if v.Private != nil {
			return bad("额外参数无效")
		}
		return nil
	}
	if q.user.Role != owner || v.Private == nil || !s.Has[requiredKey(l.Kind)] || !has(s.Scopes, l.Kind) {
		return forbidden
	}
	p := *v.Private
	if up.Local(l.Kind) {
		if p.Job == nil || p.Address != "" || p.Job.ReadOnly() || (!s.Demo && !localAllowed(s)) {
			return bad("管理参数或本机通道未就绪")
		}
		j := *p.Job
		switch l.Kind {
		case up.Settings:
			if j.Action != "write" || !j.ValidFile() {
				return bad("无效的插件文档")
			}
			l.ID = j.Category
			l.Text = j.Title() + " · 内容校验 " + a.ref("doc", string(j.Data))[:10]
		case up.RCON:
			spec, ok := ops.Find(j.Name)
			if !ok || spec.Query {
				return bad("请使用受控管理命令")
			}
			account := ""
			if spec.Target != "" {
				account = "steam_selected"
			}
			if _, _, e := ops.Build(j, account); e != nil {
				return bad(e.Error())
			}
			l.ID = spec.Key
			l.Text = up.Clean(j.Title()+" · "+ops.Mask(strings.Join(j.Args, " ")), 180)
		}
	} else {
		if p.Job != nil || !ops.Addr(p.Address) || l.Kind == up.BanIP && !ops.PublicAdmin(p.Address) {
			return bad("封禁需独立公网 IPv4，不能选网桥、内网或回环地址")
		}
		if l.ID != "" || !up.ValidText(l.Text) || len([]rune(l.Text)) > 160 {
			return bad("请填写 1 至 160 字的原因")
		}
		suffix := strings.Split(p.Address, ".")
		l.Text = "IPv4 ***." + suffix[3] + " · " + l.Text
	}
	data := encode(p)
	l.SealID = a.ref("op", s.ID, s.World, l.Kind, data)
	l.Vault = base64.RawStdEncoding.EncodeToString(a.seal("op/"+s.ID+"/"+s.World+"/"+l.Kind, data))
	return nil
}
func (a *App) readPrivate(s Server, l up.Line) (up.Secure, error) {
	var value up.Secure
	if l.Vault == "" {
		return value, nil
	}
	b, err := base64.RawStdEncoding.DecodeString(l.Vault)
	if err != nil {
		return value, dbFault
	}
	raw, e := a.open("op/"+s.ID+"/"+s.World+"/"+l.Kind, b)
	if e != nil || l.SealID != a.ref("op", s.ID, s.World, l.Kind, raw) || json.Unmarshal([]byte(raw), &value) != nil {
		return value, dbFault
	}
	return value, nil
}
func (a *App) validateContext(ctx context.Context, s Server, l up.Line) error {
	if !up.Advanced(l.Kind) {
		return nil
	}
	if !up.ValidAction(l) {
		return bad("管理操作参数不正确")
	}
	if up.Local(l.Kind) {
		op, e := a.readPrivate(s, l)
		if e != nil || op.Job == nil || op.Job.ReadOnly() || !s.Demo && !localAllowed(s) {
			return forbidden
		}
		if l.Kind == up.Settings && !s.Demo {
			check := *op.Job
			check.Action = "check-write"
			answer := a.local(ctx, s, check, "")
			if answer.Result != "ok" {
				return conflict(answer.Note)
			}
		}
		return nil
	}
	if l.Kind != up.DeleteBase && l.Kind != up.UnbanIP {
		return nil
	}
	c, e := a.client(s)
	if e != nil {
		return e
	}
	if l.Kind == up.UnbanIP {
		p, e := a.readPrivate(s, l)
		if e != nil {
			return e
		}
		rows, code := c.BanSearch(ctx, map[string]string{"active": "true", "ip": p.Address})
		if code == up.OK {
			for _, b := range rows {
				if b.Active && b.IP == p.Address {
					return nil
				}
			}
		}
		return conflict("没有匹配的有效 IP 封禁")
	}
	list, code := c.Guilds(ctx)
	if code != up.OK {
		return conflict("无法核对据点归属")
	}
	found := 0
	for _, g := range list {
		for _, camp := range g.Camps {
			if up.GUID(camp.ID) == up.GUID(l.ID) && g.Name == l.Text {
				found++
			}
		}
	}
	if found != 1 {
		return conflict("据点或公会已变化，请重新选择")
	}
	return nil
}
func (a *App) local(ctx context.Context, s Server, j ops.Job, account string) ops.Reply {
	if s.Demo {
		return a.training(s.ID).Local(j, account)
	}
	if !localAllowed(s) || a.cfg.DemoOnly || !s.Has["guard"] {
		return ops.Refuse("未配置当前世界的本机通道")
	}
	return ops.Send(ctx, os.Getenv("PAL_GUARD_SOCKET"), ops.Call{World: s.World, Job: j, Account: account})
}
func (a *App) executeLine(s Server, c *up.Client, account string, l up.Line) up.Result {
	if !up.Advanced(l.Kind) {
		return c.Execute(a.ctx, account, l)
	}
	v, e := a.readPrivate(s, l)
	if e != nil {
		return up.Result{State: "rejected", Reason: "管理参数校验失败"}
	}
	if !up.Local(l.Kind) {
		return c.Advanced(a.ctx, account, l, v)
	}
	if v.Job == nil || v.Job.ReadOnly() {
		return up.Result{State: "rejected", Reason: "命令无效"}
	}
	r := a.local(a.ctx, s, *v.Job, account)
	return up.Result{State: r.Result, Reason: up.Clean(r.Note, 190)}
}
func (a *App) ownerRoutes() {
	a.on("POST /app/servers/{id}/manage", "owner", a.localRead)
	a.on("POST /app/servers/{id}/ban-history", "owner", a.banHistory)
}
func (a *App) localRead(q *request) (any, error) {
	var v struct {
		World, Ref string
		Revision   int
		Job        ops.Job
		Proof      proof
	}
	if err := q.read(&v); err != nil {
		return nil, err
	}
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	j := v.Job
	if !s.Active || !s.Paired || s.World == "" || v.World != s.World || v.Revision != s.Revision || !j.ReadOnly() || !s.Has["guard"] {
		return nil, forbidden
	}
	if !a.rate.allow("owner-tools/"+s.ID, 80, 60) {
		return nil, slowed
	}
	account := ""
	if j.Action != "status" && j.Action != "logs" && a.drift(s.ID) {
		return nil, conflict("世界变更，请重新核对")
	}
	if j.Action == "rcon" || j.Action == "commands" {
		if !has(s.Scopes, up.RCON) {
			return nil, forbidden
		}
		if j.Action == "rcon" {
			spec, ok := ops.Find(j.Name)
			if !ok || !spec.Query {
				return nil, forbidden
			}
			if j.Name == "getip" {
				if err := a.verify(q, v.Proof); err != nil {
					return nil, err
				}
			}
			if spec.Target != "" {
				sn, err := a.sample(s, true)
				if err != nil || sn.World != s.World {
					return nil, conflict("世界变更")
				}
				p := sn.find(v.Ref)
				if p == nil || !p.Ready || p.Ref == "" {
					return nil, bad("目标不可用")
				}
				account = p.account
			}
			if _, _, err := ops.Build(j, account); err != nil {
				return nil, bad(err.Error())
			}
		}
	} else if j.Action != "status" && !has(s.Scopes, up.Settings) {
		return nil, forbidden
	}
	r := a.local(q.Context(), s, j, account)
	if r.Result != "ok" || len(r.Body) == 0 {
		return nil, bad(r.Note)
	}
	if j.Action != "status" {
		if err := audit(a.db, q.user.Name, s.ID, "local-read", j.Action, up.Clean(j.Name, 72)); err != nil {
			return nil, err
		}
	}
	return r.Body, nil
}
func (a *App) banHistory(q *request) (any, error) {
	var v struct {
		World   string
		Filters map[string]string
	}
	if err := q.read(&v); err != nil {
		return nil, err
	}
	s, sn, e := a.inspectScope(q, true)
	if e != nil {
		return nil, e
	}
	if v.World != s.World || sn.World != s.World || !sn.PluginSupported {
		return nil, conflict("站点已变更")
	}
	c, e := a.client(s)
	if e != nil {
		return nil, e
	}
	rows, code := c.BanSearch(q.Context(), v.Filters)
	if code != up.OK {
		return nil, bad(code.Text())
	}
	out := []obj{}
	for _, r := range rows {
		k := "user"
		platform, h := hint(r.UserID)
		if r.IP != "" {
			k = "ip"
			platform = "IP"
			h = "***"
			if ops.Addr(r.IP) {
				p := strings.Split(r.IP, ".")
				h += "." + p[3]
			}
		}
		out = append(out, obj{"type": k, "platform": platform, "hint": h, "active": r.Active, "at": r.BannedBy.Timestamp.UTC, "until": r.UnbannedBy.Timestamp.UTC, "issuer": up.Clean(r.BannedBy.Type, 30), "reason": up.Clean(ops.Mask(r.BannedBy.Reason), 180), "revoked": up.Clean(ops.Mask(r.UnbannedBy.Reason), 180)})
	}
	if e := audit(a.db, q.user.Name, s.ID, "ban-search", "masked", fmt.Sprint(len(out))); e != nil {
		return nil, e
	}
	return out, nil
}

// ConfigureOwner is a local, offline provisioning command. The raw credentials
// enter only on stdin. A mismatched world, game, or plugin fails closed.
func ConfigureOwner(cfg Config, input []byte) error {
	var req struct{ World, Game, Plugin, Mod string }
	if json.Unmarshal(input, &req) != nil || up.GUID(req.World) == "" || req.Game == "" || req.Plugin == "" || req.Mod == "" {
		return fmt.Errorf("invalid provisioning record")
	}
	if _, err := os.Stat(cfg.Dir + "/panel.sqlite"); err != nil {
		return fmt.Errorf("existing database required")
	}
	db, e := openStoreMode(cfg.Dir, false)
	if e != nil {
		return e
	}
	defer db.close()
	a := &App{store: db, cfg: cfg}
	ss, e := a.servers()
	if e != nil {
		return e
	}
	var match []Server
	for _, s := range ss {
		if !s.Demo && s.Paired && s.Active && s.World == up.GUID(req.World) && s.Game == req.Game && s.Plugin == req.Plugin {
			match = append(match, s)
		}
	}
	if len(match) != 1 {
		return fmt.Errorf("expected exactly one matching bound site")
	}
	s := match[0]
	k, e := a.credentials(s)
	if e != nil {
		return e
	}
	if k.Mod != "" && k.Mod != req.Mod {
		return fmt.Errorf("refusing to replace a different operations token")
	}
	keys, e := mergeKeys(s, s, k, up.Credentials{Mod: req.Mod}, nil)
	if e != nil {
		return e
	}
	s.Has = keyflags(keys)
	s.Has["guard"] = localAllowed(s)
	fullOwner(&s)
	if len(s.Scopes) != len(up.Permission) {
		return fmt.Errorf("one or more credentials missing")
	}
	s.secret = a.seal("server/"+s.ID, encode(keys))
	s.Revision++
	return a.tx(func(tx *sql.Tx) error {
		var n int
		if tx.QueryRow("SELECT COUNT(*) FROM users WHERE role='owner' AND active=1").Scan(&n) != nil || n != 1 {
			return forbidden
		}
		if tx.QueryRow("SELECT COUNT(*) FROM orders WHERE site=? AND (state IN ('running','paused') OR (state='preview' AND expires>?))", s.ID, unix()).Scan(&n) != nil || n > 0 {
			return conflict("outstanding orders")
		}
		if !changed(tx.Exec("UPDATE servers SET config=?,secret=?,rev=? WHERE id=? AND rev=?", encode(s), s.secret, s.Revision, s.ID, s.Revision-1)) {
			return dbFault
		}
		if _, e := tx.Exec("UPDATE orders SET state='expired' WHERE site=? AND state='preview'", s.ID); e != nil {
			return e
		}
		return audit(tx, "host", s.ID, "enable-owner", "site", fmt.Sprintf("%d actions", len(s.Scopes)))
	})
}
