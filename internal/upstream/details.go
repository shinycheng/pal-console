package upstream

import (
	"context"
	"palconsole/internal/catalog"
	"regexp"
	"sort"
	"strings"
)

var DetailPermission = map[string]string{"player": "REST.Player.Read", "items": "REST.Items.Read", "pals": "REST.Pals.Read", "techs": "REST.Techs.Read", "progression": "REST.Progression.Read", "guilds": "REST.Guilds.Read", "guild": "REST.Guild.Read", "bans": "REST.Banlist.Read"}
var ipPattern = regexp.MustCompile(`(\d{1,3}\.){3}\d{1,3}|(?i)([0-9a-f]{0,4}:){2,}[a-f0-9:]*`)

func Clean(s string, limit int) string {
	s = ipPattern.ReplaceAllString(strings.TrimSpace(s), "***")
	r := []rune(strings.Map(func(r rune) rune {
		if r < 32 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, s))
	if len(r) > limit {
		r = r[:limit]
	}
	return string(r)
}

type Row struct {
	Group string `json:"group"`
	Name  string `json:"name"`
	ID    string `json:"id,omitempty"`
	Count int    `json:"count,omitempty"`
	Note  string `json:"note,omitempty"`
}
type Detail struct {
	Rows     []Row          `json:"rows"`
	Values   map[string]int `json:"values,omitempty"`
	Position *Pos           `json:"position,omitempty"`
}
type invSlot struct {
	ItemID string
	Count  int
}
type container struct {
	Available *bool
	UsedSlots *int
	Slots     map[string]invSlot
}
type pet struct {
	PalID, Nickname string
	Level           int
	Passives        []string
}
type progressData struct {
	Player     struct{ Level, EXP, UnusedStatusPoints *int }
	Currencies struct{ TechnologyPoints, AncientTechnologyPoints *int }
}

func nameOf(t, id string) string {
	e, ok := catalog.Find(t, id)
	if ok {
		return e.Name
	}
	return "未收录"
}
func (c *Client) Detail(ctx context.Context, kind, account, uid string) (Detail, Code) {
	if !ValidAccount(account) || GUID(uid) == "" {
		return Detail{}, Invalid
	}
	switch kind {
	case "player", "items", "pals", "techs", "progression":
	default:
		return Detail{}, Invalid
	}
	var r struct {
		Meta struct {
			PlayerUID                             string
			TeamCount, PalboxCount, UnlockedCount *int
		}
		Player      *PluginPlayer
		Inventory   map[string]container
		Pals        struct{ Team, Palbox map[string]pet }
		Techs       struct{ Unlocked []string }
		Progression *progressData
	}
	code := c.call(ctx, read, "/"+kind+"/"+account, nil, &r)
	if code != OK {
		return Detail{}, code
	}
	bad := func() (Detail, Code) { return Detail{}, Changed }
	if kind != "player" && GUID(r.Meta.PlayerUID) != GUID(uid) {
		return bad()
	}
	data := Detail{Rows: []Row{}}
	switch kind {
	case "player":
		p := r.Player
		if p == nil || p.UserID != account || GUID(p.PlayerUID) != GUID(uid) || p.Name == "" || p.Status == "" {
			return bad()
		}
		data.Rows = append(data.Rows, Row{Group: "角色", Name: Clean(p.Name, 48), Note: Clean(p.Status, 28)}, Row{Group: "公会", Name: Clean(p.GuildName, 48)})
		data.Position = p.MapLocation
	case "items":
		if len(r.Inventory) == 0 {
			return bad()
		}
		groups := map[string]string{"Items": "物品", "KeyItems": "重要物品", "Weapons": "武器", "Armor": "装备", "Food": "食物", "DropSlot": "掉落栏"}
		available := 0
		for k, ct := range r.Inventory {
			if groups[k] == "" {
				continue
			}
			if ct.Available == nil {
				return bad()
			}
			if !*ct.Available {
				data.Rows = append(data.Rows, Row{Group: groups[k], Name: "容器不可用"})
				continue
			}
			if ct.Slots == nil || ct.UsedSlots == nil || *ct.UsedSlots != len(ct.Slots) {
				return bad()
			}
			available++
			for _, slot := range ct.Slots {
				if slot.Count < 1 || slot.ItemID == "" {
					return bad()
				}
				data.Rows = append(data.Rows, Row{Group: groups[k], Name: nameOf("item", slot.ItemID), ID: Clean(slot.ItemID, 96), Count: slot.Count})
			}
		}
		if available == 0 {
			return bad()
		}
	case "pals":
		if r.Pals.Team == nil || r.Pals.Palbox == nil || r.Meta.TeamCount == nil || r.Meta.PalboxCount == nil || *r.Meta.TeamCount != len(r.Pals.Team) || *r.Meta.PalboxCount != len(r.Pals.Palbox) {
			return bad()
		}
		for group, pets := range map[string]map[string]pet{"队伍": r.Pals.Team, "终端": r.Pals.Palbox} {
			for _, pal := range pets {
				if pal.PalID == "" || pal.Level <= 0 {
					return bad()
				}
				notes := []string{Clean(pal.Nickname, 32)}
				for _, id := range pal.Passives {
					n := nameOf("trait", id)
					if n == "未收录" {
						n += " · " + Clean(id, 72)
					}
					notes = append(notes, n)
				}
				data.Rows = append(data.Rows, Row{Group: group, Name: nameOf("pal", pal.PalID), ID: Clean(pal.PalID, 96), Count: pal.Level, Note: strings.Join(notes, " ")})
			}
		}
	case "techs":
		if r.Techs.Unlocked == nil || r.Meta.UnlockedCount == nil || *r.Meta.UnlockedCount != len(r.Techs.Unlocked) {
			return bad()
		}
		for _, id := range r.Techs.Unlocked {
			if id == "" {
				return bad()
			}
			data.Rows = append(data.Rows, Row{Group: "已学习", Name: nameOf("item", id), ID: Clean(id, 96)})
		}
	case "progression":
		p := r.Progression
		if p == nil || p.Player.Level == nil || p.Player.EXP == nil || p.Player.UnusedStatusPoints == nil || p.Currencies.TechnologyPoints == nil || p.Currencies.AncientTechnologyPoints == nil {
			return bad()
		}
		data.Values = map[string]int{"等级": *p.Player.Level, "经验": *p.Player.EXP, "剩余属性点": *p.Player.UnusedStatusPoints, "科技点": *p.Currencies.TechnologyPoints, "古代科技点": *p.Currencies.AncientTechnologyPoints}
	}
	sort.Slice(data.Rows, func(i, j int) bool {
		a, b := data.Rows[i], data.Rows[j]
		return a.Group+a.ID+a.Name < b.Group+b.ID+b.Name
	})
	return data, OK
}

type BanEntry struct {
	UserID   string
	Active   *bool
	BannedBy struct{ Timestamp struct{ UTC int64 } }
}

func (c *Client) Bans(ctx context.Context) ([]BanEntry, Code) {
	var raw struct {
		Banlist struct{ UserEntries []BanEntry }
	}
	code := c.call(ctx, read, "/banlist?active=true", nil, &raw)
	if code != OK {
		return nil, code
	}
	if raw.Banlist.UserEntries == nil {
		return nil, Changed
	}
	seen := map[string]bool{}
	for _, b := range raw.Banlist.UserEntries {
		if !ValidAccount(b.UserID) || seen[b.UserID] || b.Active == nil || !*b.Active {
			return nil, Changed
		}
		seen[b.UserID] = true
	}
	return raw.Banlist.UserEntries, OK
}

type Camp struct {
	Map   *Pos `json:"map_pos"`
	World *Pos `json:"world_pos"`
	Level int  `json:"level"`
}
type Guild struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
	Admin struct {
		Name string `json:"name"`
	} `json:"admin"`
	Camps   []Camp `json:"camps"`
	Count   int    `json:"member_count"`
	Members []struct {
		Name   string `json:"player_name"`
		Status string `json:"status"`
	} `json:"members,omitempty"`
}

func (g *Guild) clean() {
	g.Name = Clean(g.Name, 48)
	g.Admin.Name = Clean(g.Admin.Name, 48)
	for i := range g.Members {
		m := &g.Members[i]
		m.Name = Clean(m.Name, 48)
		m.Status = Clean(m.Status, 30)
	}
}
func (c *Client) Guilds(ctx context.Context) (map[string]Guild, Code) {
	var res struct {
		Meta   struct{ GuildCount *int }
		Guilds map[string]struct {
			Name  string
			Level int
			Admin struct{ Name string }
			Camps []Camp
			Count int `json:"member_count"`
		}
	}
	code := c.call(ctx, read, "/guilds", nil, &res)
	if code != OK {
		return nil, code
	}
	if res.Guilds == nil || res.Meta.GuildCount == nil || *res.Meta.GuildCount != len(res.Guilds) {
		return nil, Changed
	}
	list := map[string]Guild{}
	for id, v := range res.Guilds {
		if GUID(id) == "" || v.Name == "" {
			continue
		}
		g := Guild{Name: v.Name, Level: v.Level, Camps: v.Camps, Count: v.Count}
		g.Admin.Name = v.Admin.Name
		g.clean()
		list[id] = g
	}
	return list, OK
}
func (c *Client) Guild(ctx context.Context, id string) (Guild, Code) {
	if GUID(id) == "" {
		return Guild{}, Invalid
	}
	var res struct{ Guild Guild }
	code := c.call(ctx, read, "/guild/"+id, nil, &res)
	g := res.Guild
	if code == OK && (g.Name == "" || g.Count != len(g.Members)) {
		return Guild{}, Changed
	}
	g.clean()
	return g, code
}
