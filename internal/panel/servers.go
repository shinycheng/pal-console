package panel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"palconsole/internal/catalog"
	"palconsole/internal/sim"
	up "palconsole/internal/upstream"
)

type Limit struct {
	Once   int `json:"once"`
	Player int `json:"player"`
	Actor  int `json:"actor"`
	Site   int `json:"site"`
	Item   int `json:"item"`
}

func (l Limit) valid() bool {
	for _, n := range []int{l.Once, l.Player, l.Actor, l.Site, l.Item} {
		if n <= 0 || n > 100000000 {
			return false
		}
	}
	return l.Once <= min(l.Player, l.Actor, l.Site, l.Item)
}
func defaultLimits() map[string]Limit {
	out := map[string]Limit{}
	for k := range up.Permission {
		n := 1
		switch k {
		case up.Item:
			n = 10000
		case up.EXP:
			n = 100000
		case up.Tech, up.Ancient, up.Relic:
			n = 50
		}
		out[k] = Limit{n, 5 * n, 100 * n, 200 * n, 150 * n}
	}
	return out
}

type Server struct {
	ID       string           `json:"id"`
	Revision int              `json:"revision"`
	Name     string           `json:"name"`
	Demo     bool             `json:"demo"`
	Active   bool             `json:"active"`
	Game     string           `json:"game"`
	Plugin   string           `json:"plugin"`
	Origin   string           `json:"origin"`
	Private  bool             `json:"private"`
	World    string           `json:"world"`
	Paired   bool             `json:"paired"`
	Has      map[string]bool  `json:"has"`
	Scopes   []string         `json:"scopes"`
	Limits   map[string]Limit `json:"limits"`
	Public   bool             `json:"public"`
	Bulletin string           `json:"bulletin"`
	secret   []byte
}

func (s Server) forUser(u User) Server {
	if u.Role != owner {
		s.Game = ""
		s.Plugin = ""
		s.Origin = ""
		s.Has = nil
		s.Private = false
		s.Bulletin = ""
		s.Public = false
		list := []string{}
		limits := map[string]Limit{}
		for _, k := range s.Scopes {
			if u.can(k) {
				list = append(list, k)
				limits[k] = s.Limits[k]
			}
		}
		s.Scopes = list
		s.Limits = limits
	}
	return s
}

type scanner interface{ Scan(...any) error }

func parseServer(row scanner) (Server, error) {
	var s Server
	var data string
	var rev int
	if e := row.Scan(&data, &s.secret, &rev); e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			return s, missing
		}
		return s, e
	}
	if e := json.Unmarshal([]byte(data), &s); e != nil || s.Revision != rev {
		return Server{}, dbFault
	}
	return s, nil
}
func serverBy(db queryer, id string) (Server, error) {
	return parseServer(db.QueryRow("SELECT config,secret,rev FROM servers WHERE id=?", id))
}
func (a *App) servers() ([]Server, error) {
	rows, e := a.db.Query("SELECT config,secret,rev FROM servers ORDER BY rowid")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []Server
	for rows.Next() {
		s, e := parseServer(rows)
		if e != nil {
			return nil, e
		}
		list = append(list, s)
	}
	return list, rows.Err()
}
func (a *App) getSite(q *request, id string) (Server, error) {
	s, e := serverBy(a.db, id)
	if e != nil {
		return s, e
	}
	if !q.user.access(id, s.World) || !s.Active && q.user.Role != owner {
		return Server{}, forbidden
	}
	return s, nil
}
func (a *App) training(id string) *sim.Server {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	if a.demos[id] == nil {
		a.demos[id] = sim.New()
	}
	return a.demos[id]
}
func (a *App) credentials(s Server) (k up.Credentials, e error) {
	value, e := a.open("server/"+s.ID, s.secret)
	if e == nil {
		e = json.Unmarshal([]byte(value), &k)
	}
	return
}
func (a *App) client(s Server) (*up.Client, error) {
	if s.Demo {
		return up.New(sim.Config(), a.training(s.ID)), nil
	}
	if a.cfg.DemoOnly {
		return nil, forbidden
	}
	keys, e := a.credentials(s)
	if e != nil {
		return nil, dbFault
	}
	return up.New(up.Config{Game: s.Game, Plugin: s.Plugin, Origin: s.Origin, Private: s.Private, Keys: keys}, nil), nil
}
func mergeKeys(s, old Server, current, update up.Credentials, remove []string) (up.Credentials, error) {
	if s.Game != old.Game {
		current.Game = ""
	}
	if s.Plugin != old.Plugin {
		current.Read = ""
		current.Grant = ""
		current.Mod = ""
	}
	keys := map[string]*string{"game": &current.Game, "read": &current.Read, "grant": &current.Grant, "mod": &current.Mod}
	for _, k := range remove {
		if ptr := keys[k]; ptr != nil {
			*ptr = ""
		}
	}
	for name, value := range map[string]string{"game": update.Game, "read": update.Read, "grant": update.Grant, "mod": update.Mod} {
		if value != "" {
			if strings.ContainsAny(value, "\r\n\x00") || len(value) > 2048 {
				return current, bad("凭据格式无效")
			}
			*keys[name] = value
		}
	}
	if s.Game == "" {
		current.Game = ""
	}
	if s.Plugin == "" {
		current.Read = ""
		current.Grant = ""
		current.Mod = ""
	}
	if current.Grant != "" && (current.Read == current.Grant || current.Mod == current.Grant) || current.Mod != "" && current.Read == current.Mod {
		return current, bad("请分别使用读取、发放和处置令牌")
	}
	if s.Game != "" && current.Game == "" || s.Plugin != "" && current.Read == "" {
		return current, bad("新建或更换地址后须重新填写该地址的认证凭据")
	}
	return current, nil
}
func keyflags(k up.Credentials) map[string]bool {
	return map[string]bool{"game": k.Game != "", "read": k.Read != "", "grant": k.Grant != "", "mod": k.Mod != ""}
}
func requiredKey(k string) string {
	if up.Official(k) {
		return "game"
	}
	if up.Local(k) {
		return "guard"
	}
	if up.Moderation(k) || up.Advanced(k) {
		return "mod"
	}
	return "grant"
}
func (a *App) saveServer(q *request) (any, error) {
	var v struct {
		Server      Server
		Credentials up.Credentials
		Remove      []string
		Auto        *bool
		Proof       proof
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	s := v.Server
	s.Name = up.Clean(s.Name, 48)
	s.Bulletin = up.Clean(s.Bulletin, 180)
	if s.Name == "" {
		return nil, bad("请填写站点名称")
	}
	if !s.Demo && a.cfg.DemoOnly {
		return nil, forbidden
	}
	if e := a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	a.policy.Lock()
	defer a.policy.Unlock()
	var old Server
	var current up.Credentials
	var e error
	newSite := s.ID == ""
	if newSite {
		var n int
		if a.db.QueryRow("SELECT COUNT(*) FROM servers").Scan(&n) != nil || n >= 32 {
			return nil, bad("站点已达上限")
		}
		s.ID = hexToken(12)
		s.Active = true
	} else {
		old, e = serverBy(a.db, s.ID)
		if e != nil {
			return nil, e
		}
		if old.Demo != s.Demo || s.Revision != old.Revision {
			return nil, conflict("站点已更新或类型不一致")
		}
		current, e = a.credentials(old)
		if e != nil {
			return nil, e
		}
	}
	s.World = old.World
	s.Paired = old.Paired
	s.Revision = old.Revision + 1
	if s.Demo {
		s.Game = ""
		s.Plugin = ""
		s.Origin = ""
		s.Private = false
		current = sim.Config().Keys
		if newSite {
			s.World = sim.BaseWorld
			s.Paired = true
			s.Limits = defaultLimits()
			s.Scopes = nil
		}
	} else {
		if s.Game != "" {
			if s.Game, e = up.Normalize(s.Game, up.GameRoot); e != nil {
				return nil, bad(e.Error())
			}
		}
		if s.Plugin != "" {
			if s.Plugin, e = up.Normalize(s.Plugin, up.PluginRoot); e != nil {
				return nil, bad(e.Error())
			}
		}
		if s.Plugin == "" && s.Game == "" {
			return nil, bad("请至少设置一个 REST 地址")
		}
		if !up.Origin(s.Origin) {
			return nil, bad("插件 Origin 只能填写协议、主机和端口")
		}
		current, e = mergeKeys(s, old, current, v.Credentials, v.Remove)
		if e != nil {
			return nil, e
		}
		if s.Plugin != old.Plugin || s.Game != old.Game {
			s.Paired = false
			s.World = ""
		}
	}
	s.Has = keyflags(current)
	s.Has["guard"] = s.Demo || localAllowed(s)
	if s.Demo && newSite || v.Auto != nil && *v.Auto || newSite && v.Auto == nil && len(s.Scopes) == 0 {
		fullOwner(&s)
	}
	if len(s.Scopes) > len(up.Permission) || len(s.Limits) > len(up.Permission) {
		return nil, bad("权限项过多")
	}
	for _, k := range s.Scopes {
		if up.Permission[k] == "" || !s.Limits[k].valid() {
			return nil, bad("启用的操作必须配置每次、角色、操作人、单品和全站上限")
		}
		if !s.Has[requiredKey(k)] {
			return nil, bad("缺少 " + up.Permission[k] + " 所需的独立凭据")
		}
	}
	if s.Scopes == nil {
		s.Scopes = []string{}
	}
	if s.Limits == nil {
		s.Limits = defaultLimits()
	}
	s.secret = a.seal("server/"+s.ID, encode(current))
	e = a.tx(func(tx *sql.Tx) error {
		if newSite {
			_, e = tx.Exec("INSERT INTO servers VALUES(?,?,?,?)", s.ID, encode(s), s.secret, s.Revision)
		} else {
			if !changed(tx.Exec("UPDATE servers SET config=?,secret=?,rev=? WHERE id=? AND rev=?", encode(s), s.secret, s.Revision, s.ID, old.Revision)) {
				return conflict("站点已更新")
			}
			_, e = tx.Exec("UPDATE orders SET state='expired' WHERE site=? AND state='preview'", s.ID)
			if e == nil && (!s.Active || old.Game != s.Game || old.Plugin != s.Plugin) {
				_, e = tx.Exec("UPDATE tokens SET revoked=1 WHERE site=?", s.ID)
			}
		}
		if e != nil {
			return e
		}
		return audit(tx, q.user.Name, s.ID, "server", s.ID, "configured")
	})
	if e != nil {
		return nil, e
	}
	a.invalidate(s.ID)
	return s, nil
}
func (a *App) invalidate(id string) { a.cacheMu.Lock(); delete(a.cache, id); a.cacheMu.Unlock() }
func (a *App) bind(q *request) (any, error) {
	var v struct {
		World, Ref string
		Revision   int
		Proof      proof
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	if e := a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	if !s.Active || s.Revision != v.Revision {
		return nil, conflict("站点已停用或版本变化")
	}
	snap, e := a.sample(s, true)
	if e != nil {
		return nil, e
	}
	if !snap.probe.GameSupported() || snap.World != v.World {
		return nil, conflict("无法确认游戏版本与世界")
	}
	paired := false
	if v.Ref != "" {
		p := snap.find(v.Ref)
		if !snap.probe.PluginSupported() || p == nil || !p.Ready {
			return nil, conflict("请选择两个接口均已核对的在线角色")
		}
		paired = true
	}
	a.policy.Lock()
	defer a.policy.Unlock()
	s.Paired = paired
	s.World = snap.World
	s.Revision++
	e = a.tx(func(tx *sql.Tx) error {
		if !changed(tx.Exec("UPDATE servers SET config=?,rev=? WHERE id=? AND rev=?", encode(s), s.Revision, s.ID, v.Revision)) {
			return conflict("站点已变化")
		}
		if _, err := tx.Exec("DELETE FROM meta WHERE k=?", "drift/"+s.ID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE orders SET state='expired' WHERE site=? AND state='preview'", s.ID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE tokens SET revoked=1 WHERE site=? AND world<>?", s.ID, s.World); err != nil {
			return err
		}
		return audit(tx, q.user.Name, s.ID, "bind", s.World, "ok")
	})
	a.invalidate(s.ID)
	return s, e
}
func (a *App) drift(id string) bool {
	var n int
	return a.db.QueryRow("SELECT COUNT(*) FROM meta WHERE k=?", "drift/"+id).Scan(&n) != nil || n != 0
}

func (a *App) serverRoutes() {
	a.on("GET /app/servers", "user", func(q *request) (any, error) {
		ss, e := a.servers()
		if e != nil {
			return nil, e
		}
		out := []Server{}
		for _, s := range ss {
			if q.user.access(s.ID, s.World) && (s.Active || q.user.Role == owner) {
				out = append(out, s.forUser(q.user))
			}
		}
		visibleGuard := ""
		if q.user.Role == owner {
			visibleGuard = guardGame()
		}
		return obj{"servers": out, "limits": defaultLimits(), "permissions": up.Permission, "details": up.DetailPermission, "catalog": catalog.Version, "gameVersion": up.GameVersion, "pluginVersion": up.PluginVersion, "relics": up.Relics, "channels": up.Channels, "guardGame": visibleGuard}, nil
	})
	a.on("POST /app/servers", "owner", a.saveServer)
	a.on("POST /app/servers/{id}/bind", "owner", a.bind)
	a.on("POST /app/servers/{id}/test", "owner", func(q *request) (any, error) { return a.status(q, q.PathValue("id"), true) })
	a.on("GET /app/servers/{id}/status", "user", func(q *request) (any, error) { return a.status(q, q.PathValue("id"), false) })
	a.on("GET /app/players", "user", func(q *request) (any, error) { return a.status(q, q.URL.Query().Get("site"), false) })
	a.on("POST /app/servers/{id}/simulate", "owner", func(q *request) (any, error) {
		s, e := a.getSite(q, q.PathValue("id"))
		if e != nil {
			return nil, e
		}
		if !s.Demo {
			return nil, forbidden
		}
		var v struct{ Scenario string }
		if e = q.read(&v); e != nil {
			return nil, e
		}
		if !a.training(s.ID).Set(v.Scenario) {
			return nil, bad("未知演练场景")
		}
		a.invalidate(s.ID)
		return a.status(q, s.ID, true)
	})
	a.on("GET /app/servers/{id}/events", "user", a.events)
	a.on("GET /app/servers/{id}/players/{ref}/{kind}", "user", a.detail)
	a.on("GET /app/servers/{id}/guilds", "user", a.guilds)
	a.on("GET /app/servers/{id}/bans", "user", a.bans)
}
func (a *App) events(q *request) (any, error) {
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	if !s.Active {
		return nil, forbidden
	}
	h := q.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("X-Accel-Buffering", "no")
	flush := http.NewResponseController(q.w).Flush
	tick := time.NewTicker(8 * time.Second)
	defer tick.Stop()
	ctx, cancel := context.WithTimeout(q.Context(), 2*time.Minute)
	defer cancel()
	for {
		if _, _, err := a.authenticate(q.Request); err != nil {
			return nil, nil
		}
		n, err := serverBy(a.db, s.ID)
		if err != nil || !n.Active || n.Revision != s.Revision {
			fmt.Fprint(q.w, "event: reset\ndata: 1\n\n")
			flush()
			return nil, nil
		}
		snap, err := a.sample(s, false)
		if err != nil {
			return nil, nil
		}
		if _, err = fmt.Fprintf(q.w, "data: %d\n\n", snap.At); err != nil {
			return nil, nil
		}
		if flush() != nil {
			return nil, nil
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return nil, nil
		case <-a.ctx.Done():
			return nil, nil
		}
	}
}
