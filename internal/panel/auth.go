package panel

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"palconsole/internal/upstream"
)

const owner = "owner"
const observer = "observer"
const operator = "operator"
const distributor = "distributor"

type User struct {
	Name      string            `json:"name"`
	Role      string            `json:"role"`
	Active    bool              `json:"active"`
	Revision  int               `json:"revision"`
	Sites     map[string]string `json:"sites"`
	Abilities []string          `json:"abilities"`
}

func (u User) access(id, world string) bool {
	if !u.Active {
		return false
	}
	if u.Role == owner {
		return true
	}
	return world != "" && u.Sites[id] == world
}
func has(a []string, v string) bool {
	for _, s := range a {
		if s == v {
			return true
		}
	}
	return false
}
func (u User) can(kind string) bool {
	if !u.Active {
		return false
	}
	if u.Role == owner {
		return true
	}
	return (u.Role == operator && (kind == upstream.Kick || upstream.Official(kind)) || u.Role == distributor && upstream.Reward(kind)) && has(u.Abilities, kind)
}

type session struct {
	ID      string `json:"id"`
	CSRF    string `json:"csrf,omitempty"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires"`
	Recent  int64  `json:"recent,omitempty"`
}
type setup struct {
	session string
	rev     int

	seed, hash, name, invite string
	expires                  int64
}
type proof struct {
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
}

var nameRe = regexp.MustCompile(`^[\p{Han}a-zA-Z0-9_-]{2,30}$`)
var invalidLogin = &fault{401, "账号、密码或动态码无效，请检查设备时间或使用恢复码"}

func userBy(db queryer, name string) (u User, err error) {
	var sites, abilities string
	err = db.QueryRow("SELECT name,role,active,revision,sites,abilities FROM users WHERE name=?", name).Scan(&u.Name, &u.Role, &u.Active, &u.Revision, &sites, &abilities)
	if err == nil {
		err = json.Unmarshal([]byte(sites), &u.Sites)
	}
	if err == nil {
		err = json.Unmarshal([]byte(abilities), &u.Abilities)
	}
	return
}
func (a *App) authenticate(r *http.Request) (User, session, error) {
	var u User
	var s session
	cookie, e := r.Cookie(a.cfg.cookie)
	if e != nil || len(cookie.Value) != 43 {
		return u, s, needLogin
	}
	var actor string
	var revision int
	e = a.db.QueryRow("SELECT id,actor,created,expires,recent,revision FROM sessions WHERE hash=? AND expires>?", digest(cookie.Value), unix()).Scan(&s.ID, &actor, &s.Created, &s.Expires, &s.Recent, &revision)
	if e != nil {
		return u, s, needLogin
	}
	u, e = userBy(a.db, actor)
	if e != nil || !u.Active || u.Revision != revision {
		return User{}, session{}, needLogin
	}
	s.CSRF = a.ref("csrf", cookie.Value)
	return u, s, nil
}
func (a *App) setCookie(w http.ResponseWriter, value string) {
	c := http.Cookie{Name: a.cfg.cookie, Value: value, Path: a.cfg.prefix, SameSite: http.SameSiteStrictMode, Secure: a.cfg.secure, HttpOnly: true}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, &c)
}
func (a *App) addSession(tx *sql.Tx, u User) (string, error) {
	raw := token(32)
	ttl := int64(900)
	if a.cfg.secure {
		ttl = 3600
	}
	now := unix()
	_, e := tx.Exec("INSERT INTO sessions(hash,id,actor,created,expires,recent,revision) VALUES(?,?,?,?,?,?,?)", digest(raw), hexToken(12), u.Name, now, now+ttl, now, u.Revision)
	if e == nil {
		_, e = tx.Exec("DELETE FROM sessions WHERE actor=? AND hash NOT IN (SELECT hash FROM sessions WHERE actor=? ORDER BY created DESC,rowid DESC LIMIT 8)", u.Name, u.Name)
	}
	return raw, e
}
func (a *App) bootstrap(q *request) (any, error) {
	var n int
	if a.db.QueryRow("SELECT count(*) FROM users WHERE role='owner'").Scan(&n) != nil {
		return nil, dbFault
	}
	out := obj{"initialized": n > 0, "version": Version, "mode": a.cfg.Transport, "publicHTTP": a.cfg.AllowPublicHTTP && !a.cfg.secure, "readAPI": a.cfg.AllowAPI, "simulationOnly": a.cfg.DemoOnly}
	if u, s, e := a.authenticate(q.Request); e == nil {
		out["user"] = u
		out["session"] = s
	}
	return out, nil
}

// IssueOwner is only called through the private host control socket.
func (a *App) IssueOwner(reset bool) (string, error) {
	a.policy.Lock()
	defer a.policy.Unlock()
	raw := token(24)
	err := a.tx(func(tx *sql.Tx) error {
		actor, purpose := "@claim", "claim"
		var existing string
		e := tx.QueryRow("SELECT name FROM users WHERE role='owner'").Scan(&existing)
		if e == nil {
			if !reset {
				return errors.New("服主已绑定，无法再次初始化")
			}
			actor, purpose = existing, "reset"
			if !changed(tx.Exec("UPDATE users SET active=0,revision=revision+1 WHERE name=?", actor)) {
				return dbFault
			}
			if _, e = tx.Exec("UPDATE orders SET state='expired' WHERE actor=? AND state='preview'", actor); e != nil {
				return e
			}
			if _, e = tx.Exec("DELETE FROM sessions WHERE actor=?", actor); e != nil {
				return e
			}
		} else if !errors.Is(e, sql.ErrNoRows) || reset {
			return errors.New("当前状态不允许此操作")
		}
		_, e = tx.Exec("INSERT OR REPLACE INTO invites VALUES(?,?,'owner','{}','[]',?,?)", digest(raw), actor, unix()+900, purpose)
		if e != nil {
			return e
		}
		return audit(tx, "host", "", purpose, actor, "issued")
	})
	if err != nil {
		return "", err
	}
	return raw, nil
}
func (a *App) hashPassword(p string) (string, error) {
	if utf8.RuneCountInString(p) < 12 || len(p) > 72 || strings.TrimSpace(p) != p {
		return "", bad("请设置至少 12 个字符且不超过 72 字节的独立密码，首尾不要有空格")
	}
	select {
	case a.passwords <- struct{}{}:
		defer func() { <-a.passwords }()
	case <-time.After(700 * time.Millisecond):
		return "", slowed
	}
	h, e := bcrypt.GenerateFromPassword([]byte(p), 12)
	return string(h), e
}
func (a *App) setupStart(q *request) (any, error) {
	if !a.rate.allow("setup"+q.peer, 12, 60) {
		return nil, slowed
	}
	var v struct{ Name, Password, Invite string }
	if e := q.read(&v); e != nil {
		return nil, e
	}
	if !nameRe.MatchString(v.Name) {
		return nil, bad("账号应为 2 至 30 位中文、字母、数字、下划线或连字符")
	}
	inv := digest(strings.TrimSpace(v.Invite))
	var actor, purpose string
	e := a.db.QueryRow("SELECT actor,purpose FROM invites WHERE hash=? AND expires>?", inv, unix()).Scan(&actor, &purpose)
	if e != nil || purpose != "claim" && v.Name != actor {
		return nil, bad("认领码或邀请已失效，请核对账号和有效期")
	}
	hash, e := a.hashPassword(v.Password)
	if e != nil {
		return nil, e
	}
	key, e := totp.Generate(totp.GenerateOpts{Issuer: "Pal Console", AccountName: v.Name, Digits: otp.DigitsSix, Period: 30, SecretSize: 20})
	if e != nil {
		return nil, e
	}
	id := token(24)
	a.authMu.Lock()
	defer a.authMu.Unlock()
	for k, item := range a.enroll {
		if item.expires <= unix() {
			delete(a.enroll, k)
		}
	}
	if len(a.enroll) >= 100 {
		return nil, slowed
	}
	a.enroll[id] = setup{seed: key.Secret(), hash: hash, name: v.Name, invite: inv, expires: unix() + 300}
	return obj{"challenge": id, "secret": key.Secret(), "uri": key.URL()}, nil
}
func otpStep(secret, code string) int64 {
	if len(code) != 6 {
		return 0
	}
	t := unix() / 30
	for _, step := range []int64{t, t - 1, t + 1} {
		match, e := totp.ValidateCustom(code, secret, time.Unix(step*30, 0), totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if match && e == nil {
			return step
		}
	}
	return 0
}
func (a *App) setupFinish(q *request) (any, error) {
	if !a.rate.allow("bind"+q.peer, 10, 60) {
		return nil, slowed
	}
	var v struct{ Challenge, Code string }
	if e := q.read(&v); e != nil {
		return nil, e
	}
	a.authMu.Lock()
	item, ok := a.enroll[v.Challenge]
	a.authMu.Unlock()
	if !ok || item.expires < unix() || item.session != "" {
		return nil, bad("绑定已过期，请重新开始")
	}
	step := otpStep(item.seed, v.Code)
	if step == 0 {
		return nil, bad("动态码不正确，请检查时间")
	}
	var raw string
	var codes, hashes []string
	for range 8 {
		code := hexToken(10)
		codes = append(codes, code)
		hashes = append(hashes, digest(code))
	}
	a.policy.Lock()
	defer a.policy.Unlock()
	err := a.tx(func(tx *sql.Tx) error {
		var role, sites, abilities, actor, purpose string
		e := tx.QueryRow("SELECT actor,purpose,role,sites,abilities FROM invites WHERE hash=? AND expires>?", item.invite, unix()).Scan(&actor, &purpose, &role, &sites, &abilities)
		if e != nil || purpose != "claim" && actor != item.name {
			return conflict("认领码已失效")
		}
		seed := a.seal("totp/"+item.name, item.seed)
		if purpose == "reset" || purpose == "rebind" {
			if !changed(tx.Exec("UPDATE users SET hash=?,totp=?,last_step=?,recovery=?,active=1,revision=revision+1 WHERE name=? AND role=?", item.hash, seed, step, encode(hashes), actor, role)) {
				return conflict("恢复对象已改变")
			}
			if _, e = tx.Exec("DELETE FROM sessions WHERE actor=?", actor); e != nil {
				return e
			}
		} else {
			if role == owner {
				var n int
				if tx.QueryRow("SELECT COUNT(*) FROM users WHERE role='owner'").Scan(&n) != nil || n > 0 {
					return conflict("服主已绑定")
				}
			}
			if !changed(tx.Exec("INSERT INTO users VALUES(?,?,1,1,?,?,?,?,?,?)", item.name, role, sites, abilities, item.hash, seed, step, encode(hashes))) {
				return conflict("账号不可用")
			}
		}
		if !changed(tx.Exec("DELETE FROM invites WHERE hash=?", item.invite)) {
			return conflict("凭证已使用")
		}
		u, e := userBy(tx, item.name)
		if e != nil {
			return e
		}
		raw, e = a.addSession(tx, u)
		if e != nil {
			return e
		}
		return audit(tx, item.name, "", purpose, item.name, "bound")
	})
	if err != nil {
		return nil, err
	}
	a.authMu.Lock()
	delete(a.enroll, v.Challenge)
	a.authMu.Unlock()
	a.setCookie(q.w, raw)
	return obj{"recovery": codes}, nil
}
func (a *App) checkPassword(name, password string) (int, error) {
	if len(password) > 72 || password == "" {
		return 0, invalidLogin
	}
	select {
	case a.passwords <- struct{}{}:
		defer func() { <-a.passwords }()
	case <-time.After(700 * time.Millisecond):
		return 0, slowed
	}
	var hash []byte
	var rev int
	if a.db.QueryRow("SELECT hash,revision FROM users WHERE active=1 AND name=?", name).Scan(&hash, &rev) != nil {
		// Avoid a fast path for nonexistent users.
		_, _ = bcrypt.GenerateFromPassword([]byte("constant dummy input"), 12)
		return 0, invalidLogin
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil {
		return 0, invalidLogin
	}
	return rev, nil
}
func (a *App) checkCode(tx *sql.Tx, name, code string) error {
	var box []byte
	var last int64
	var saved string
	if tx.QueryRow("SELECT totp,last_step,recovery FROM users WHERE name=?", name).Scan(&box, &last, &saved) != nil {
		return invalidLogin
	}
	secret, e := a.open("totp/"+name, box)
	if e != nil {
		return dbFault
	}
	code = strings.TrimSpace(code)
	if step := otpStep(secret, code); step > last && changed(tx.Exec("UPDATE users SET last_step=? WHERE name=? AND last_step<?", step, name, step)) {
		return nil
	}
	var hashes []string
	if json.Unmarshal([]byte(saved), &hashes) != nil {
		return dbFault
	}
	h := digest(code)
	for i, ref := range hashes {
		if subtle.ConstantTimeCompare([]byte(h), []byte(ref)) == 1 {
			hashes = append(hashes[:i], hashes[i+1:]...)
			if !changed(tx.Exec("UPDATE users SET recovery=? WHERE name=?", encode(hashes), name)) {
				return dbFault
			}
			return audit(tx, name, "", "recovery", name, "used")
		}
	}
	return invalidLogin
}
func (a *App) login(q *request) (any, error) {
	var v struct{ Name, Password, Code string }
	if e := q.read(&v); e != nil {
		return nil, e
	}
	if !a.authRate.allow("login"+q.peer, 15, 60) || !a.authRate.allow("name"+a.ref(v.Name), 10, 60) {
		return nil, slowed
	}
	rev, e := a.checkPassword(v.Name, v.Password)
	if e != nil {
		audit(a.db, "guest", "", "login", "", "denied")
		return nil, e
	}
	var raw string
	e = a.tx(func(tx *sql.Tx) error {
		u, e := userBy(tx, v.Name)
		if e != nil || !u.Active || rev != u.Revision {
			return invalidLogin
		}
		if e = a.checkCode(tx, u.Name, v.Code); e != nil {
			return e
		}
		raw, e = a.addSession(tx, u)
		if e != nil {
			return e
		}
		return audit(tx, u.Name, "", "login", "", "ok")
	})
	if e != nil {
		audit(a.db, "guest", "", "login", "", "denied")
		return nil, e
	}
	a.setCookie(q.w, raw)
	return obj{"ok": true}, nil
}

// A new password proof is required for every confirmation. MFA freshness is tied to this session.
func (a *App) verify(q *request, p proof) error {
	if !a.rate.allow("verify"+q.user.Name, 20, 60) {
		return slowed
	}
	rev, e := a.checkPassword(q.user.Name, p.Password)
	if e == slowed {
		return e
	}
	if e != nil || rev != q.user.Revision {
		return bad("二次认证密码有误或账号状态已变化")
	}
	return a.tx(func(tx *sql.Tx) error {
		var recent int64
		e := tx.QueryRow("SELECT recent FROM sessions WHERE actor=? AND id=? AND revision=? AND expires>?", q.user.Name, q.session.ID, rev, unix()).Scan(&recent)
		if e != nil {
			return needLogin
		}
		if recent+300 <= unix() || p.Code != "" {
			if a.checkCode(tx, q.user.Name, p.Code) != nil {
				return needAgain
			}
			q.w.Header().Set("X-Verified-At", fmt.Sprint(unix()))
			if !changed(tx.Exec("UPDATE sessions SET recent=? WHERE id=?", unix(), q.session.ID)) {
				return needLogin
			}
		}
		return nil
	})
}
func (a *App) authRoutes() {
	a.on("GET /app/bootstrap", "open", a.bootstrap)
	a.on("POST /app/setup", "open", a.setupStart)
	a.on("POST /app/setup/finish", "open", a.setupFinish)
	a.on("POST /app/login", "open", a.login)
	a.on("POST /app/logout", "user", func(q *request) (any, error) {
		_, e := a.db.Exec("DELETE FROM sessions WHERE id=?", q.session.ID)
		a.setCookie(q.w, "")
		return obj{"ok": true}, e
	})
	a.on("GET /app/sessions", "user", func(q *request) (any, error) {
		rows, e := a.db.Query("SELECT id,created,expires FROM sessions WHERE actor=? AND expires>? ORDER BY created DESC", q.user.Name, unix())
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		out := []session{}
		for rows.Next() {
			var s session
			if e = rows.Scan(&s.ID, &s.Created, &s.Expires); e != nil {
				return nil, e
			}
			out = append(out, s)
		}
		return out, rows.Err()
	})
	a.on("POST /app/sessions/{id}/revoke", "user", func(q *request) (any, error) {
		if !changed(a.db.Exec("DELETE FROM sessions WHERE actor=? AND id=?", q.user.Name, q.PathValue("id"))) {
			return nil, missing
		}
		return obj{"ok": true}, audit(a.db, q.user.Name, "", "session", "", "revoked")
	})
	a.on("GET /app/users", "owner", a.listUsers)
	a.on("POST /app/users", "owner", a.manageUser)
	a.on("POST /app/password", "user", a.changePassword)
	a.on("POST /app/totp", "user", a.rotateStart)
	a.on("POST /app/totp/finish", "user", a.rotateFinish)
}

func (a *App) listUsers(q *request) (any, error) {
	rows, e := a.db.Query("SELECT name FROM users ORDER BY name")
	if e != nil {
		return nil, e
	}
	var names []string
	for rows.Next() {
		var n string
		if e = rows.Scan(&n); e != nil {
			rows.Close()
			return nil, e
		}
		names = append(names, n)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	result := []User{}
	for _, n := range names {
		u, e := userBy(a.db, n)
		if e != nil {
			return nil, e
		}
		result = append(result, u)
	}
	invites := []obj{}
	rows, e = a.db.Query("SELECT actor,role,expires FROM invites WHERE purpose IN ('invite','rebind') AND expires>?", unix())
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var n, r string
		var exp int64
		if e = rows.Scan(&n, &r, &exp); e != nil {
			return nil, e
		}
		invites = append(invites, obj{"name": n, "role": r, "expires": exp})
	}
	return obj{"users": result, "invites": invites}, rows.Err()
}
func (a *App) manageUser(q *request) (any, error) {
	var v struct {
		Action string
		User   User
		Proof  proof
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	u := v.User
	if !nameRe.MatchString(u.Name) || u.Name == q.user.Name {
		return nil, bad("请选择有效的其他账号")
	}
	if e := a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	a.policy.Lock()
	defer a.policy.Unlock()
	out := obj{"ok": true}
	err := a.tx(func(tx *sql.Tx) error {
		if v.Action == "reset" {
			target, e := userBy(tx, u.Name)
			if e != nil || target.Role == owner || target.Revision != u.Revision {
				return conflict("成员状态已更新")
			}
			if !changed(tx.Exec("UPDATE users SET active=0,revision=revision+1,hash='',totp=X'',recovery='[]' WHERE name=? AND revision=?", target.Name, target.Revision)) {
				return conflict("账号已更新")
			}
			if _, e = tx.Exec("DELETE FROM sessions WHERE actor=?", u.Name); e != nil {
				return e
			}
			if _, e = tx.Exec("UPDATE orders SET state='expired' WHERE actor=? AND state='preview'", u.Name); e != nil {
				return e
			}
			raw := token(24)
			expires := unix() + 1800
			if _, e = tx.Exec("INSERT OR REPLACE INTO invites VALUES(?,?,?,?,?,?,'rebind')", digest(raw), target.Name, target.Role, encode(target.Sites), encode(target.Abilities), expires); e != nil {
				return e
			}
			out["invite"] = raw
			out["expires"] = expires
		} else if v.Action == "revoke" {
			if !changed(tx.Exec("DELETE FROM invites WHERE actor=? AND purpose IN ('invite','rebind')", u.Name)) {
				return missing
			}
		} else {
			if u.Role != observer && u.Role != operator && u.Role != distributor {
				return bad("角色无效")
			}
			if u.Active {
				if len(u.Sites) < 1 {
					return bad("请选择已绑定的站点和世界")
				}
				for id, world := range u.Sites {
					srv, e := serverBy(tx, id)
					if e != nil || srv.World == "" || srv.World != world {
						return conflict("世界未绑定或已变化")
					}
				}
			}
			for _, k := range u.Abilities {
				check := u
				check.Active = true
				if !check.can(k) {
					return bad("该角色不能授予所选能力")
				}
			}
			if v.Action == "invite" {
				var n int
				if tx.QueryRow("SELECT count(*) FROM users WHERE name=?", u.Name).Scan(&n) != nil || n > 0 || !u.Active {
					return conflict("账号已存在或已停用")
				}
				raw := token(24)
				expires := unix() + 1800
				if _, e := tx.Exec("INSERT OR REPLACE INTO invites VALUES(?,?,?,?,?,?,'invite')", digest(raw), u.Name, u.Role, encode(u.Sites), encode(u.Abilities), expires); e != nil {
					return e
				}
				out["invite"] = raw
				out["expires"] = expires
			} else if v.Action == "update" {
				if u.Active {
					var length int
					if tx.QueryRow("SELECT length(hash) FROM users WHERE name=?", u.Name).Scan(&length) != nil || length == 0 {
						return conflict("该账号需要先重新绑定验证器")
					}
				}
				if _, err := tx.Exec("DELETE FROM invites WHERE actor=? AND purpose='rebind'", u.Name); err != nil {
					return err
				}
				if !changed(tx.Exec("UPDATE users SET role=?,active=?,revision=revision+1,sites=?,abilities=? WHERE name=? AND role!='owner' AND revision=?", u.Role, u.Active, encode(u.Sites), encode(u.Abilities), u.Name, u.Revision)) {
					return conflict("账号已被更新")
				}
				if _, e := tx.Exec("DELETE FROM sessions WHERE actor=?", u.Name); e != nil {
					return e
				}
				if _, e := tx.Exec("UPDATE orders SET state='expired' WHERE actor=? AND state='preview'", u.Name); e != nil {
					return e
				}
			} else {
				return bad("不支持的操作")
			}
		}
		return audit(tx, q.user.Name, "", "user."+v.Action, u.Name, "ok")
	})
	return out, err
}
func (a *App) changePassword(q *request) (any, error) {
	var v struct {
		Proof       proof
		NewPassword string
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	if e := a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	hash, e := a.hashPassword(v.NewPassword)
	if e != nil {
		return nil, e
	}
	a.policy.Lock()
	defer a.policy.Unlock()
	e = a.tx(func(tx *sql.Tx) error {
		if !changed(tx.Exec("UPDATE users SET hash=?,revision=revision+1 WHERE name=? AND revision=?", hash, q.user.Name, q.user.Revision)) {
			return conflict("账号状态已变化")
		}
		if _, err := tx.Exec("DELETE FROM sessions WHERE actor=?", q.user.Name); err != nil {
			return err
		}
		return audit(tx, q.user.Name, "", "password", "", "changed")
	})
	if e == nil {
		a.setCookie(q.w, "")
	}
	return obj{"ok": true}, e
}

func (a *App) rotateStart(q *request) (any, error) {
	var v struct{ Proof proof }
	if e := q.read(&v); e != nil {
		return nil, e
	}
	if e := a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	key, e := totp.Generate(totp.GenerateOpts{Issuer: "Pal Console", AccountName: q.user.Name, Digits: otp.DigitsSix, Period: 30, SecretSize: 20})
	if e != nil {
		return nil, e
	}
	a.authMu.Lock()
	defer a.authMu.Unlock()
	for id, item := range a.enroll {
		if item.session == q.session.ID || item.expires < unix() {
			delete(a.enroll, id)
		}
	}
	if len(a.enroll) > 100 {
		return nil, slowed
	}
	id := token(24)
	a.enroll[id] = setup{seed: key.Secret(), name: q.user.Name, session: q.session.ID, rev: q.user.Revision, expires: unix() + 300}
	return obj{"challenge": id, "secret": key.Secret(), "uri": key.URL()}, nil
}
func (a *App) rotateFinish(q *request) (any, error) {
	if !a.rate.allow("rotate/"+q.user.Name, 8, 60) {
		return nil, slowed
	}
	var v struct{ Challenge, Code string }
	if e := q.read(&v); e != nil {
		return nil, e
	}
	a.authMu.Lock()
	item, ok := a.enroll[v.Challenge]
	a.authMu.Unlock()
	if !ok || item.expires <= unix() || item.name != q.user.Name || item.session != q.session.ID || item.rev != q.user.Revision {
		return nil, conflict("更换验证器请求已失效")
	}
	step := otpStep(item.seed, v.Code)
	if step == 0 {
		return nil, bad("动态码不正确")
	}
	codes, hashes := []string{}, []string{}
	for range 8 {
		v := hexToken(10)
		codes = append(codes, v)
		hashes = append(hashes, digest(v))
	}
	var raw string
	a.policy.Lock()
	defer a.policy.Unlock()
	e := a.tx(func(tx *sql.Tx) error {
		if !changed(tx.Exec(`UPDATE users SET totp=?,last_step=?,recovery=?,revision=revision+1
   WHERE name=? AND active=1 AND revision=? AND EXISTS(SELECT 1 FROM sessions WHERE actor=? AND id=? AND expires>?)`,
			a.seal("totp/"+item.name, item.seed), step, encode(hashes), item.name, item.rev, item.name, item.session, unix())) {
			return needLogin
		}
		if _, e := tx.Exec("DELETE FROM sessions WHERE actor=?", item.name); e != nil {
			return e
		}
		u, e := userBy(tx, item.name)
		if e != nil {
			return e
		}
		raw, e = a.addSession(tx, u)
		if e != nil {
			return e
		}
		return audit(tx, u.Name, "", "totp", u.Name, "changed")
	})
	if e != nil {
		return nil, e
	}
	a.authMu.Lock()
	delete(a.enroll, v.Challenge)
	a.authMu.Unlock()
	a.setCookie(q.w, raw)
	return obj{"recovery": codes}, nil
}
