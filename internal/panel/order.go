package panel

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"palconsole/internal/catalog"
	up "palconsole/internal/upstream"
)

var businessRE = regexp.MustCompile(`^[A-Za-z0-9_-]{12,80}$`)

type Draft struct {
	Private  *up.Secure `json:"private,omitempty"`
	Site     string     `json:"site"`
	World    string     `json:"world"`
	Business string     `json:"business"`
	Catalog  string     `json:"catalog"`
	Refs     []string   `json:"refs"`
	Lines    []up.Line  `json:"lines"`
	Bundle   string     `json:"bundle,omitempty"`
	Version  int        `json:"version,omitempty"`
}
type Target struct {
	Ref     string `json:"ref"`
	Name    string `json:"name"`
	Hint    string `json:"hint"`
	Skip    bool   `json:"skip"`
	account string
}
type Payload struct {
	SiteName  string         `json:"siteName"`
	Targets   []Target       `json:"targets"`
	Lines     []up.Line      `json:"lines"`
	Totals    []int          `json:"totals"`
	Templates map[string]int `json:"templates"`
	Bundle    string         `json:"bundle,omitempty"`
	Version   int            `json:"version,omitempty"`
	Catalog   string         `json:"catalog"`
	Repeat    bool           `json:"repeat"`
	Mode      string         `json:"mode"`
	Demo      bool           `json:"demo"`
}
type Order struct {
	ID                 string         `json:"id"`
	Site               string         `json:"site"`
	World              string         `json:"world"`
	Actor              string         `json:"actor"`
	Business           string         `json:"business"`
	Payload            Payload        `json:"payload"`
	Created            int64          `json:"created"`
	Expires            int64          `json:"expires"`
	Confirmed          int64          `json:"confirmed"`
	State              string         `json:"state"`
	Result             string         `json:"result"`
	Receipts           []Receipt      `json:"receipts,omitempty"`
	Counts             map[string]int `json:"counts"`
	Revision           int            `json:"revision"`
	UserRev            int            `json:"-"`
	Fingerprint        string         `json:"fingerprint"`
	signature, session string
}
type Receipt struct {
	ID        string  `json:"id"`
	Ref       string  `json:"ref"`
	Line      up.Line `json:"line"`
	State     string  `json:"state"`
	Reason    string  `json:"reason"`
	Sent      int64   `json:"sent"`
	Completed int64   `json:"completed"`
	Evidence  string  `json:"evidence,omitempty"`
}

const orderSQL = `SELECT id,site,world,actor,business,signature,revision,account_rev,payload,created,expires,state,fingerprint,session_id,confirmed FROM orders `

func scanOrder(row scanner) (o Order, e error) {
	var data string
	e = row.Scan(&o.ID, &o.Site, &o.World, &o.Actor, &o.Business, &o.signature, &o.Revision, &o.UserRev, &data, &o.Created, &o.Expires, &o.State, &o.Fingerprint, &o.session, &o.Confirmed)
	if e != nil {
		return
	}
	e = json.Unmarshal([]byte(data), &o.Payload)
	return
}
func byOrder(db queryer, id string) (Order, error) {
	o, e := scanOrder(db.QueryRow(orderSQL+" WHERE id=?", id))
	if errors.Is(e, sql.ErrNoRows) {
		e = missing
	}
	return o, e
}
func allowedOrder(u User, o Order) bool {
	return u.access(o.Site, o.World) && (u.Role == owner || u.Role != observer && u.Name == o.Actor)
}
func (a *App) authorize(q *request, id string) (Order, error) {
	o, e := byOrder(a.db, id)
	if e != nil {
		return o, e
	}
	if !allowedOrder(q.user, o) {
		return Order{}, forbidden
	}
	return o, nil
}
func (o *Order) receipts(db queryer) error {
	rows, e := db.Query("SELECT id,ref,detail,state,reason,sent,completed,evidence FROM lines WHERE order_id=? ORDER BY pos", o.ID)
	if e != nil {
		return e
	}
	defer rows.Close()
	o.Receipts = nil
	o.Counts = map[string]int{}
	for rows.Next() {
		var l Receipt
		var raw string
		if rows.Scan(&l.ID, &l.Ref, &raw, &l.State, &l.Reason, &l.Sent, &l.Completed, &l.Evidence) != nil || json.Unmarshal([]byte(raw), &l.Line) != nil {
			return dbFault
		}
		o.Receipts = append(o.Receipts, l)
		o.Counts[l.State]++
	}
	if rows.Err() != nil {
		return dbFault
	}
	o.Result = o.State
	if o.State == "closed" {
		switch {
		case o.Counts["unknown"] > 0 || o.Counts["sending"] > 0:
			o.Result = "unknown"
		case o.Counts["ok"] == len(o.Receipts):
			o.Result = "ok"
		case o.Counts["ok"] > 0:
			o.Result = "partial"
		case o.Counts["rejected"] > 0:
			o.Result = "rejected"
		default:
			o.Result = "skipped"
		}
	}
	if o.State == "preview" && o.Expires <= unix() {
		o.Result = "expired"
	}
	return nil
}

// Template-backed actions use the same approval and budget as direct templates.
func usesTemplate(l up.Line) bool {
	return (l.Kind == up.Egg || l.Kind == up.Spawn) && l.File != ""
}

func allowedLine(s Server, u User, l up.Line) bool {
	allowed := func(kind string) bool {
		return u.can(kind) && has(s.Scopes, kind) && s.Has[requiredKey(kind)]
	}
	return allowed(l.Kind) && (!usesTemplate(l) || allowed(up.Template) && s.Limits[up.Template].valid())
}

func checkPolicy(s Server, u User, p Payload, snap *snapshot) error {
	if !s.Active || !u.access(s.ID, s.World) {
		return forbidden
	}
	if s.World == "" || snap.World != s.World || !snap.GameSupported || s.Revision != snap.Revision {
		return conflict("站点、版本或世界未通过核对")
	}
	if len(p.Lines) == 0 || p.Catalog != catalog.Version {
		return conflict("请重新选择当前版本的奖励")
	}
	for _, l := range p.Lines {
		if !allowedLine(s, u, l) {
			return forbidden
		}
		if !s.Limits[l.Kind].valid() {
			return conflict("未配置该项的全部额度")
		}
		if l.Kind == up.Save && (snap.Codes["metrics"] != up.OK || snap.Codes["players"] != up.OK || snap.Metrics.FPS == nil || *snap.Metrics.FPS <= 0 || snap.Metrics.Online == nil || snap.Count == nil || *snap.Count != *snap.Metrics.Online || snap.Disagree) {
			return conflict("世界运行指标不完整，已阻止保存")
		}
		if !up.Official(l.Kind) {
			if !s.Paired || !snap.PluginSupported || snap.Codes["roster"] != up.OK || snap.Count == nil {
				return conflict("当前无法交叉验证两份玩家名单或站点未配对")
			}
		}
	}
	return nil
}
func (a *App) targets(s Server, sn *snapshot, refs []string, line up.Line) ([]Target, error) {
	kind := line.Kind
	if kind == up.RCON {
		private, err := a.readPrivate(s, line)
		if err != nil || private.Job == nil {
			return nil, bad("管理命令不可用")
		}
		return localTargets(s, sn, refs, *private.Job)
	}
	if up.Advanced(kind) && kind != up.Message && len(refs) > 1 {
		return nil, bad("该操作一次限一个目标")
	}
	if up.ServerAction(kind) {
		if len(refs) != 0 {
			return nil, bad("该命令不能指定玩家")
		}
		return []Target{{Ref: "server", Name: s.Name}}, nil
	}
	if len(refs) < 1 || len(refs) > 128 || up.Moderation(kind) && len(refs) != 1 {
		return nil, bad("请选择正确数量的目标")
	}
	if kind == up.Unban {
		c, e := a.client(s)
		if e != nil {
			return nil, e
		}
		bans, e := a.banList(s, c)
		if e != nil {
			return nil, e
		}
		for _, b := range bans {
			if b.Ref == refs[0] {
				return []Target{{Ref: b.Ref, Name: "封禁账号", Hint: b.Platform + " " + b.Hint, account: b.account}}, nil
			}
		}
		return nil, conflict("封禁名单已发生变化")
	}
	out := []Target{}
	for _, ref := range refs {
		p := sn.find(ref)
		if p == nil || p.Ref == "" || !p.Ready && p.State != "offline" {
			return nil, conflict("目标身份未就绪、目标已变化或无法核对")
		}
		if !p.Ready && up.Moderation(kind) {
			return nil, conflict("目标不在线")
		}
		out = append(out, Target{Ref: p.Ref, Name: p.Name, Hint: p.Platform + " " + p.Hint, Skip: !p.Ready, account: p.account})
	}
	return out, nil
}
func validateResources(db queryer, s Server, p *Payload, build bool) error {
	if p.Bundle != "" {
		b, e := latest(db, s, "bundle", p.Bundle)
		if e != nil || !b.Enabled || b.Version != p.Version || encode(p.Lines) != encode(b.Lines) {
			return conflict("礼包版本或内容已变化，请重新预览")
		}
	}
	for _, l := range p.Lines {
		v, e := validateLine(db, s, l)
		if e != nil {
			return e
		}
		if l.File != "" {
			if build {
				p.Templates[l.File] = v
			} else if p.Templates[l.File] != v {
				return conflict("已批准模板的版本发生变化")
			}
		}
	}
	return nil
}
func subject(l up.Line) string {
	switch l.Kind {
	case up.Template:
		return l.File
	case up.Egg:
		return l.ID
	case up.Item, up.Pal, up.Relic, up.DeleteBase:
		return l.ID
	}
	return l.Kind
}

// Quota is computed inside the same IMMEDIATE transaction as reservations. Pending,
// sending, accepted and unknown lines count. Unresolved sends also block later days until reviewed.
const budgetCTE = `WITH active AS (
 SELECT l.kind,l.ref,l.subject,l.amount,o.actor,l.detail FROM lines l JOIN orders o ON o.id=l.order_id
 WHERE o.site=? AND o.world=? AND l.state IN ('queued','sending','ok','unknown')
 AND (o.confirmed>=? OR l.state IN ('unknown','queued','sending'))),
 billed AS (SELECT kind,ref,subject,amount,actor FROM active
 UNION ALL SELECT 'template',ref,json_extract(detail,'$.file'),amount,actor FROM active
 WHERE kind IN ('egg','summonPal') AND coalesce(json_extract(detail,'$.file'),'')<>'') `

func quotas(db queryer, s Server, actor string, p Payload, now int64) error {
	if err := guardUnresolved(db, s, p); err != nil {
		return err
	}
	start := time.Unix(now, 0).UTC().Truncate(24 * time.Hour).Unix()
	type amount struct {
		site, user   int64
		player, item map[string]int64
	}
	totals := map[string]*amount{}
	// Template-backed eggs and summons also consume the shared template budget.
	lines := slices.Clone(p.Lines)
	for _, l := range p.Lines {
		if usesTemplate(l) {
			lines = append(lines, up.Line{Kind: up.Template, File: l.File, Amount: l.Amount})
		}
	}
	for _, l := range lines {
		totals[l.Kind] = &amount{player: map[string]int64{}, item: map[string]int64{}}
	}
	rows, e := db.Query(budgetCTE+`SELECT kind,ref,subject,actor,sum(amount) FROM billed GROUP BY kind,ref,subject,actor`, s.ID, s.World, start)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var k, who, item, user string
		var sum int64
		if e = rows.Scan(&k, &who, &item, &user, &sum); e != nil {
			return e
		}
		t := totals[k]
		if t == nil {
			continue
		}
		t.site += sum
		t.player[who] += sum
		t.item[item] += sum
		if actor == user {
			t.user += sum
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	perOrder := map[string]int{}
	for _, l := range lines {
		lim := s.Limits[l.Kind]
		t := totals[l.Kind]
		item := subject(l)
		perOrder[l.Kind+"/"+item] += l.Amount
		if perOrder[l.Kind+"/"+item] > lim.Once {
			return conflict("超出单次发放上限 · " + item)
		}
		for _, target := range p.Targets {
			if target.Skip {
				continue
			}
			n := int64(l.Amount)
			t.site += n
			t.user += n
			t.item[item] += n
			t.player[target.Ref] += n
			switch {
			case target.Ref != "server" && t.player[target.Ref] > int64(lim.Player):
				return conflict("角色日额度不足 · " + target.Name)
			case t.user > int64(lim.Actor):
				return conflict("操作人日额度不足 · " + l.Kind)
			case t.item[item] > int64(lim.Item):
				return conflict("单品日额度不足 · " + item)
			case t.site > int64(lim.Site):
				return conflict("站点日额度不足 · " + l.Kind)
			}
		}
	}
	return nil
}
func digestPayload(p Payload) string {
	p.Repeat = false
	p.Lines = slices.Clone(p.Lines)
	for i := range p.Lines {
		p.Lines[i].Vault = ""
	}
	return digest(encode(p))
}
func (a *App) preview(q *request) (any, error) {
	var v Draft
	if e := q.read(&v); e != nil {
		return nil, e
	}
	if !businessRE.MatchString(v.Business) || strings.HasPrefix(v.Business, "plan_") || v.Catalog != catalog.Version {
		return nil, bad("业务编号或目录版本无效")
	}
	if q.user.Role == observer {
		return nil, forbidden
	}
	if !a.rate.allow("preview/"+q.user.Name, 30, 60) {
		return nil, slowed
	}
	s, e := a.getSite(q, v.Site)
	if e != nil {
		return nil, e
	}
	if v.World != s.World || s.World == "" || a.drift(s.ID) {
		return nil, conflict("请在绑定的当前世界重新预览")
	}
	slices.Sort(v.Refs)
	v.Refs = slices.Compact(v.Refs)
	signature := digest(encode(v))
	if prev, err := scanOrder(a.db.QueryRow(orderSQL+"WHERE site=? AND business=?", s.ID, v.Business)); err == nil {
		if prev.Confirmed == 0 && (prev.State != "preview" || prev.Expires <= unix()) {
			return nil, conflict("旧预览已失效，请换新业务编号重新预览")
		}
		if prev.Actor != q.user.Name || prev.signature != signature {
			return nil, conflict("同一业务编号已用于另一份申请")
		}
		if err = prev.receipts(a.db); err != nil {
			return nil, err
		}
		return prev, nil
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	if e := a.prepareExtra(q, s, &v); e != nil {
		return nil, e
	}
	if v.Bundle != "" {
		if len(v.Lines) > 0 {
			return nil, bad("使用礼包时不能覆盖明细")
		}
		res, e := latest(a.db, s, "bundle", v.Bundle)
		if e != nil || !res.Enabled || res.Version != v.Version {
			return nil, conflict("礼包不存在、已停用或版本已变化")
		}
		v.Lines = res.Lines
	} else if v.Version != 0 {
		return nil, bad("请核对礼包版本")
	}
	if len(v.Lines) < 1 || len(v.Lines) > 24 {
		return nil, bad("请添加 1 至 24 条明细")
	}
	p := Payload{SiteName: s.Name, Lines: v.Lines, Bundle: v.Bundle, Version: v.Version, Catalog: v.Catalog, Templates: map[string]int{}, Mode: "grant", Demo: s.Demo}
	for _, l := range v.Lines {
		if !q.user.can(l.Kind) {
			return nil, forbidden
		}
		if !up.Reward(l.Kind) {
			if len(v.Lines) != 1 {
				return nil, bad("运营命令须单独确认")
			}
			p.Mode = l.Kind
		}
	}
	sn, e := a.sample(s, true)
	if e != nil {
		return nil, e
	}
	if e = checkPolicy(s, q.user, p, sn); e != nil {
		return nil, e
	}
	if e = a.validateContext(q.Context(), s, p.Lines[0]); e != nil {
		return nil, e
	}
	p.Targets, e = a.targets(s, sn, v.Refs, p.Lines[0])
	if e != nil {
		return nil, e
	}
	n := 0
	for _, t := range p.Targets {
		if !t.Skip {
			n++
		}
	}
	if n == 0 {
		return nil, conflict("没有可执行的在线目标")
	}
	for _, l := range p.Lines {
		p.Totals = append(p.Totals, l.Amount*n)
	}
	o := Order{ID: hexToken(16), Business: v.Business, Site: s.ID, Actor: q.user.Name, World: s.World, Revision: s.Revision, UserRev: q.user.Revision, Created: unix(), Expires: unix() + 180, State: "preview", Result: "preview", session: q.session.ID, signature: signature, Payload: p}
	e = a.tx(func(tx *sql.Tx) error {
		if e := currentPolicy(tx, o, true); e != nil {
			return e
		}
		if e := validateResources(tx, s, &o.Payload, true); e != nil {
			return e
		}
		if e := quotas(tx, s, q.user.Name, p, o.Created); e != nil {
			return e
		}
		o.Fingerprint = digestPayload(o.Payload)
		count, e := duplicates(tx, o)
		if e != nil {
			return e
		}
		o.Payload.Repeat = count > 0
		if e := insertOrder(tx, o); e != nil {
			return e
		}
		return audit(tx, o.Actor, o.Site, "preview", o.ID, "created")
	})
	return o, e
}
func insertOrder(tx *sql.Tx, o Order) error {
	_, e := tx.Exec("INSERT INTO orders VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", o.ID, o.Site, o.World, o.Actor, o.Business, o.signature, o.Revision, o.UserRev, encode(o.Payload), o.Created, o.Expires, o.State, o.Fingerprint, o.session, o.Confirmed)
	if e != nil && strings.Contains(e.Error(), "UNIQUE") {
		return conflict("业务编号已存在，请查询原单")
	}
	return e
}
func currentPolicy(db queryer, o Order, requireSession bool) error {
	s, e := serverBy(db, o.Site)
	if e != nil {
		return e
	}
	if !s.Active || s.Revision != o.Revision || s.World != o.World {
		return conflict("站点或世界已变化")
	}
	var n int
	if db.QueryRow("SELECT COUNT(*) FROM meta WHERE k=?", "drift/"+o.Site).Scan(&n) != nil || n > 0 {
		return conflict("检测到世界变化，请重新绑定")
	}
	u, e := userBy(db, o.Actor)
	if e != nil || !u.Active || !u.access(o.Site, o.World) || u.Revision != o.UserRev {
		return forbidden
	}
	for _, l := range o.Payload.Lines {
		if !allowedLine(s, u, l) || !s.Limits[l.Kind].valid() {
			return forbidden
		}
	}
	if requireSession && o.session != "" {
		if db.QueryRow("SELECT count(*) FROM sessions WHERE id=? AND actor=? AND expires>?", o.session, o.Actor, unix()).Scan(&n) != nil || n != 1 {
			return needLogin
		}
	}
	return nil
}
func duplicates(db queryer, o Order) (int, error) {
	var n int
	e := db.QueryRow("SELECT COUNT(*) FROM orders WHERE site=? AND world=? AND fingerprint=? AND confirmed>=? AND id<>?", o.Site, o.World, o.Fingerprint, unix()-600, o.ID).Scan(&n)
	return n, e
}
func reserve(tx *sql.Tx, o Order) error {
	pos := 0
	for _, t := range o.Payload.Targets {
		for _, l := range o.Payload.Lines {
			state, msg := "queued", "等待执行"
			if t.Skip {
				state, msg = "skipped", "预览时已离线"
			}
			if _, e := tx.Exec("INSERT INTO lines(id,order_id,pos,ref,kind,subject,amount,detail,state,reason) VALUES(?,?,?,?,?,?,?,?,?,?)", hexToken(12), o.ID, pos, t.Ref, l.Kind, subject(l), l.Amount, encode(l), state, msg); e != nil {
				return e
			}
			pos++
		}
	}
	return nil
}

// A different business number must not bypass a previous indeterminate write.
// An unrelated item or recipient is allowed to proceed.
func guardUnresolved(db queryer, s Server, p Payload) error {
	rows, e := db.Query(`SELECT l.ref,l.kind,l.subject,coalesce(json_extract(l.detail,'$.file'),'')
 FROM lines l JOIN orders o ON o.id=l.order_id
 WHERE o.site=? AND o.world=? AND l.state='unknown'`, s.ID, s.World)
	if e != nil {
		return e
	}
	defer rows.Close()
	blocked := map[[3]string]bool{}
	for rows.Next() {
		var ref, kind, subject, file string
		if e = rows.Scan(&ref, &kind, &subject, &file); e != nil {
			return e
		}
		blocked[[3]string{ref, kind, subject}] = true
		if file != "" {
			blocked[[3]string{ref, up.Template, file}] = true
		}
	}
	if rows.Err() != nil {
		return rows.Err()
	}
	for _, t := range p.Targets {
		if t.Skip {
			continue
		}
		for _, l := range p.Lines {
			if blocked[[3]string{t.Ref, l.Kind, subject(l)}] || l.File != "" && blocked[[3]string{t.Ref, up.Template, l.File}] {
				return conflict("该目标有同类待核实回执，请先核对操作记录")
			}
		}
	}
	return nil
}
