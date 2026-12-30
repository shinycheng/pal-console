package panel

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"palconsole/internal/catalog"
	up "palconsole/internal/upstream"
)

type PalDraft struct {
	PalID             string
	Level             int
	Gender            string
	Nickname          string
	Shiny             bool
	Passives          []string
	PartnerSkillLevel int
}
type Resource struct {
	Kind    string    `json:"kind"`
	Label   string    `json:"label"`
	Desc    string    `json:"desc"`
	Version int       `json:"version"`
	Enabled bool      `json:"enabled"`
	Lines   []up.Line `json:"lines,omitempty"`
	Draft   *PalDraft `json:"draft,omitempty"`
	Created int64     `json:"created"`
}

func latest(db queryer, s Server, kind, label string) (res Resource, e error) {
	var raw string
	if e = db.QueryRow("SELECT data FROM library WHERE site=? AND world=? AND kind=? AND label=? ORDER BY version DESC LIMIT 1", s.ID, s.World, kind, label).Scan(&raw); e != nil {
		return
	}
	e = json.Unmarshal([]byte(raw), &res)
	return
}
func (a *App) library(q *request) (any, error) {
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	if q.user.Role == observer {
		return nil, forbidden
	}
	rows, e := a.db.Query(`SELECT data FROM library l WHERE site=? AND world=? AND version=(SELECT MAX(version) FROM library WHERE site=l.site AND world=l.world AND kind=l.kind AND label=l.label) ORDER BY created DESC`, s.ID, s.World)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []Resource{}
	for rows.Next() {
		var raw string
		var r Resource
		if rows.Scan(&raw) != nil || json.Unmarshal([]byte(raw), &r) != nil {
			return nil, dbFault
		}
		if r.Enabled || q.user.Role == owner {
			list = append(list, r)
		}
	}
	return list, rows.Err()
}
func (a *App) updateLibrary(q *request) (any, error) {
	var v struct {
		World     string
		Revision  int
		Resource  Resource
		Installed bool
		Proof     proof
	}
	if e := q.read(&v); e != nil {
		return nil, e
	}
	s, e := a.getSite(q, q.PathValue("id"))
	if e != nil {
		return nil, e
	}
	if !s.Active || s.World == "" || a.drift(s.ID) || v.World != s.World || v.Revision != s.Revision {
		return nil, conflict("请先绑定当前世界")
	}
	r := v.Resource
	r.Desc = up.Clean(r.Desc, 160)
	if r.Label == "" || up.Clean(r.Label, 72) != r.Label {
		return nil, bad("请填写规范的名称")
	}
	switch r.Kind {
	case "template":
		p := r.Draft
		if !up.SafeFile(r.Label) || p == nil || len(r.Lines) != 0 {
			return nil, bad("模板文件名仅允许字母、数字、下划线和连字符，扩展名 .json")
		}
		if !known("pal", p.PalID) || !levelOK(p.Level) || !has([]string{"None", "Male", "Female"}, p.Gender) || len(p.Passives) > 4 || p.PartnerSkillLevel < 1 || p.PartnerSkillLevel > 5 {
			return nil, bad("种类、等级、性别、伙伴技能或被动词条超限")
		}
		if up.Clean(p.Nickname, 24) != p.Nickname {
			return nil, bad("请检查昵称")
		}
		for i, id := range p.Passives {
			if !known("trait", id) || has(p.Passives[:i], id) {
				return nil, bad("词条重复或未收录")
			}
		}
		if r.Enabled && !v.Installed {
			return nil, bad("需由服主确认同名文件已在游戏侧安装并核准")
		}
	case "bundle":
		if r.Draft != nil || len(r.Lines) < 1 || len(r.Lines) > 24 {
			return nil, bad("礼包支持 1 至 24 项奖励")
		}
	default:
		return nil, bad("类型无效")
	}
	if e := a.verify(q, v.Proof); e != nil {
		return nil, e
	}
	a.policy.Lock()
	defer a.policy.Unlock()
	e = a.tx(func(tx *sql.Tx) error {
		current, err := serverBy(tx, s.ID)
		if err != nil || current.Revision != s.Revision {
			return conflict("站点已变化")
		}
		old, err := latest(tx, s, r.Kind, r.Label)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if old.Version != r.Version {
			return conflict("版本冲突，请刷新后修改")
		}
		if r.Kind == "bundle" && r.Enabled {
			perItem := map[string]int{}
			for _, l := range r.Lines {
				key := l.Kind + "/" + subject(l)
				perItem[key] += l.Amount
				if perItem[key] > s.Limits[l.Kind].Once {
					return bad("礼包明细超出该站点单次额度")
				}
				if l.Kind == up.Egg && l.File != "" {
					t := up.Template + "/" + l.File
					perItem[t] += l.Amount
					if perItem[t] > s.Limits[up.Template].Once {
						return bad("模板蛋与同名模板共用单次额度")
					}
				}
				if !up.Reward(l.Kind) {
					return bad("礼包只能包含发放项")
				}
				if _, e := validateLine(tx, s, l); e != nil {
					return e
				}
			}
		}
		r.Version++
		r.Created = unix()
		if _, err = tx.Exec("INSERT INTO library VALUES(?,?,?,?,?,?,?,?)", s.ID, s.World, r.Kind, r.Label, r.Version, encode(r), r.Enabled, r.Created); err != nil {
			return err
		}
		return audit(tx, q.user.Name, s.ID, "library."+r.Kind, r.Label, fmt.Sprint(r.Version))
	})
	return r, e
}
func known(k, id string) bool { _, ok := catalog.Find(k, id); return ok }
func levelOK(v int) bool      { return v >= 1 && v <= 65 }
func validateLine(db queryer, s Server, l up.Line) (int, error) {
	if l.Amount < 1 || l.Amount > up.MaxAmount {
		return 0, bad("数量须为范围内正整数")
	}
	if up.Advanced(l.Kind) {
		if !up.ValidAction(l) {
			return 0, bad("请核对操作参数、目标和数量")
		}
		if l.Kind == up.Spawn && l.File != "" {
			r, e := latest(db, s, "template", l.File)
			if e != nil || !r.Enabled {
				return 0, bad("召唤模板未批准")
			}
			return r.Version, nil
		}
		return 0, nil
	}
	if l.Pos != nil || l.Vault != "" || l.SealID != "" {
		return 0, bad("奖励不能携带管理参数")
	}
	if l.Kind != up.Pal && l.Kind != up.Egg && l.Level != 0 || l.Kind != up.Egg && l.Species != "" || l.Kind != up.Template && l.Kind != up.Egg && l.File != "" {
		return 0, bad("该类型不接受额外的等级、种类或文件")
	}
	if l.Kind != up.Pal && l.Kind != up.Item && l.Kind != up.Egg && l.Kind != up.Relic && l.ID != "" {
		return 0, bad("该类型不接受额外的 ID")
	}
	if l.Text != "" && (up.Reward(l.Kind) || l.Kind == up.Save || up.Clean(l.Text, 200) != l.Text) {
		return 0, bad("请核对文本长度及内容，不要包含地址或换行")
	}
	switch l.Kind {
	case up.Item:
		if !known("item", l.ID) {
			return 0, bad("未收录的物品")
		}
	case up.Pal:
		if !known("pal", l.ID) || !levelOK(l.Level) || l.Amount != 1 {
			return 0, bad("请选择已收录的帕鲁，等级范围为 1 至 65，每项 1 只")
		}
	case up.Egg:
		if !known("egg", l.ID) || l.Amount != 1 || (l.File == "") == (l.Species == "") || l.File != "" && l.Level != 0 || l.Species != "" && (!levelOK(l.Level) || !known("pal", l.Species)) {
			return 0, bad("蛋中须指定一种帕鲁及等级，或一个已批准模板")
		}
	case up.Template:
		if l.Amount != 1 || l.File == "" {
			return 0, bad("请选择已批准模板")
		}
	case up.Relic:
		if !has(up.Relics, l.ID) {
			return 0, bad("未知的遗物类型")
		}
	case up.EXP, up.Tech, up.Ancient:
	case up.Announce, up.Ban, up.Unban, up.Kick:
		if l.Text == "" || l.Amount != 1 {
			return 0, bad("请填写公告或处置原因")
		}
	case up.Save:
		if l.Amount != 1 {
			return 0, bad("保存命令数量必须为 1")
		}
	default:
		return 0, bad("不支持该操作")
	}
	if l.File != "" {
		r, e := latest(db, s, "template", l.File)
		if e != nil || !up.SafeFile(l.File) || !r.Enabled {
			return 0, bad("模板尚未获准或已停用")
		}
		return r.Version, nil
	}
	return 0, nil
}
func (a *App) prefs(actor string) ([]string, []string) {
	favorites, recent := []string{}, []string{}
	var f, r string
	if a.db.QueryRow("SELECT favorites,recent FROM prefs WHERE actor=?", actor).Scan(&f, &r) == nil {
		_ = json.Unmarshal([]byte(f), &favorites)
		_ = json.Unmarshal([]byte(r), &recent)
	}
	return favorites, recent
}
func (a *App) libraryRoutes() {
	a.on("GET /app/catalog", "user", func(q *request) (any, error) {
		p := q.URL.Query()
		items := catalog.Search(p.Get("type"), p.Get("q"), p.Get("category"))
		f, r := a.prefs(q.user.Name)
		return obj{"version": catalog.Version, "entries": items, "favorites": f, "recent": r}, nil
	})
	a.on("POST /app/catalog/favorite", "user", func(q *request) (any, error) {
		var v struct{ Key string }
		if e := q.read(&v); e != nil {
			return nil, e
		}
		t, id, ok := strings.Cut(v.Key, "/")
		if !ok || !known(t, id) {
			return nil, bad("目录项不存在")
		}
		f, _ := a.prefs(q.user.Name)
		if n := slices.Index(f, v.Key); n >= 0 {
			f = slices.Delete(f, n, n+1)
		} else if len(f) < 200 {
			f = append(f, v.Key)
		} else {
			return nil, bad("收藏已达上限")
		}
		_, e := a.db.Exec("INSERT INTO prefs VALUES(?,?,'[]') ON CONFLICT(actor) DO UPDATE SET favorites=excluded.favorites", q.user.Name, encode(f))
		return obj{"favorites": f}, e
	})
	a.on("GET /app/servers/{id}/library", "user", a.library)
	a.on("POST /app/servers/{id}/library", "owner", a.updateLibrary)
}
