package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"palconsole/internal/ops"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	Relic      = "relic"
	Learn      = "learntech"
	Forget     = "forgettech"
	Spawn      = "summonPal"
	NPC        = "summonNPC"
	DeleteBase = "deletebase"
	BanIP      = "banip"
	UnbanIP    = "unbanip"
	Message    = "message"
	Broadcast  = "broadcast"
	Alert      = "alert"
	Reload     = "reload"
	RCON       = "rcon"
	Settings   = "config"
)

var Relics = []string{"CapturePower", "HungerReduction", "SwimSpeed", "FoodDecayReduction", "JumpPower", "GliderSpeed", "ClimbSpeed", "StatusAilmentResist", "StaminaReduction", "SphereHoming", "ExpBonus", "RainbowPassiveRate", "MoveSpeed"}
var Channels = []string{"PlayerChat", "PlayerGlobalChat", "PlayerGuildChat", "PlayerLogNormal", "PlayerLogImportant", "PlayerLogVeryImportant"}
var extraPermissions = map[string]string{
	Learn: "REST.Techs.Learn", Forget: "REST.Techs.Forget", Spawn: "REST.Summon.Pal", NPC: "REST.Summon.NPC", DeleteBase: "REST.Base.Delete",
	BanIP: "REST.Punishments.BanIP", UnbanIP: "REST.Punishments.UnbanIP", Message: "REST.Messages.Send · 6 种渠道",
	Broadcast: "REST.Messages.Broadcast", Alert: "REST.Messages.Alert", Reload: "REST.Reload.Config", RCON: "本机守护 · 受控 RCON", Settings: "本机守护 · 插件文件",
}

func init() {
	for k, v := range extraPermissions {
		Permission[k] = v
	}
	Permission[Relic] = "REST.Progression.Give"
}
func Advanced(k string) bool { return extraPermissions[k] != "" }
func Local(k string) bool    { return k == RCON || k == Settings }
func ServerAction(k string) bool {
	return Official(k) || slices.Contains([]string{Spawn, NPC, DeleteBase, BanIP, UnbanIP, Broadcast, Alert, Reload, Settings}, k)
}
func Dangerous(k string) bool {
	return slices.Contains([]string{DeleteBase, Forget, BanIP, UnbanIP, Reload, Settings, RCON}, k)
}

type Options struct {
	X                  float64  `json:"x"`
	Y                  float64  `json:"y"`
	Z                  float64  `json:"z"`
	Uncapturable       bool     `json:"uncapturable,omitempty"`
	DisableAI          bool     `json:"disableAI,omitempty"`
	DisableDamageMeter bool     `json:"disableDamageMeter,omitempty"`
	DisableStatuses    []string `json:"disableStatuses,omitempty"`
}
type Secure struct {
	Address string   `json:"address,omitempty"`
	Job     *ops.Job `json:"job,omitempty"`
}

var SafeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$`)

func TechIDs(raw string) bool {
	if raw == "All" {
		return true
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 64 {
		return false
	}
	for i, v := range parts {
		if !SafeID.MatchString(v) || strings.EqualFold(v, "All") || slices.Contains(parts[:i], v) {
			return false
		}
	}
	return len(parts) > 0
}
func ValidText(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && len([]rune(s)) <= 200 && strings.Count(s, "\n") <= 5 && Clean(strings.ReplaceAll(s, "\n", " "), 200) == strings.ReplaceAll(s, "\n", " ")
}
func (p *Options) valid(npc bool) bool {
	if p == nil || !(math.Abs(p.X) <= 1000000 && math.Abs(p.Y) <= 1000000 && math.Abs(p.Z) <= 1000000) || len(p.DisableStatuses) > 24 || npc && (len(p.DisableStatuses) > 0 || p.DisableDamageMeter) {
		return false
	}
	for _, x := range p.DisableStatuses {
		if !SafeID.MatchString(x) {
			return false
		}
	}
	return true
}
func ValidAction(l Line) bool {
	if l.Amount != 1 || l.Species != "" || l.Kind != Spawn && l.File != "" || (l.Kind != Spawn && l.Kind != NPC) && (l.Pos != nil || l.Level != 0) {
		return false
	}
	if (l.Vault != "") != slices.Contains([]string{BanIP, UnbanIP, RCON, Settings}, l.Kind) {
		return false
	}
	switch l.Kind {
	case Learn, Forget:
		return TechIDs(l.ID) && l.Text == ""
	case Broadcast, Alert:
		return l.ID == "" && ValidText(l.Text)
	case Message:
		return slices.Contains(Channels, l.ID) && ValidText(l.Text)
	case Reload:
		return l.Text == "" && l.ID == ""
	case Spawn, NPC:
		return l.Pos.valid(l.Kind == NPC) && l.Text == "" && ((l.File == "" && SafeID.MatchString(l.ID) && l.Level >= 1 && l.Level <= 65) || (l.Kind == Spawn && l.ID == "" && SafeFile(l.File) && l.Level == 0))
	case DeleteBase:
		return GUID(l.ID) != "" && l.Text != "" && Clean(l.Text, 160) == l.Text
	case BanIP, UnbanIP:
		return l.ID == "" && ValidText(l.Text)
	case RCON, Settings:
		return l.ID != "" && l.Text != "" && len(l.Vault) < 200000
	}
	return false
}
func (c *Client) Advanced(ctx context.Context, user string, l Line, private Secure) Result {
	if !ValidAction(l) {
		return outcome(Invalid)
	}
	path := ""
	b := map[string]any{}
	switch l.Kind {
	case Spawn, NPC:
		opt := l.Pos
		b["X"], b["Y"], b["Z"] = opt.X, opt.Y, opt.Z
		b["Uncapturable"], b["DisableAI"] = opt.Uncapturable, opt.DisableAI
		if l.Kind == Spawn {
			path = "/summon/pal"
			b["DisableDamageMeter"] = opt.DisableDamageMeter
			if len(opt.DisableStatuses) > 0 {
				b["DisableStatuses"] = opt.DisableStatuses
			}
			if l.File != "" {
				b["PalTemplate"] = l.File
			} else {
				b["PalID"] = l.ID
				b["Level"] = l.Level
			}
		} else {
			path = "/summon/npc"
			b["NPCID"] = l.ID
			b["Level"] = l.Level
		}
	case Learn, Forget:
		if !ValidAccount(user) {
			return outcome(Invalid)
		}
		path = "/" + l.Kind + "/" + user
		if strings.Contains(l.ID, ",") {
			b["Technology"] = strings.Split(l.ID, ",")
		} else {
			b["Technology"] = l.ID
		}
	case DeleteBase:
		path = "/deletebase/" + l.ID
	case BanIP, UnbanIP:
		if !ops.Addr(private.Address) {
			return outcome(Invalid)
		}
		path = "/" + l.Kind + "/" + private.Address
		b["Reason"] = l.Text
	case Message:
		if !ValidAccount(user) {
			return outcome(Invalid)
		}
		path = "/SendPlayerMessage"
		b["UserID"] = user
		b["SendType"] = l.ID
		b["Message"] = l.Text
	case Broadcast:
		path = "/Broadcast"
		b["Message"] = l.Text
	case Alert:
		path = "/Alert"
		b["Message"] = l.Text
	case Reload:
		path = "/ReloadConfig"
	default:
		return outcome(Invalid)
	}
	var r struct {
		Success   bool
		SentCount *int
		IP        string
		Summoned  struct {
			Type, PalID, NPCID, PalTemplate string
			Level                           int
			X, Y, Z                         *float64
		}
		BaseCamp struct{ ID string }
		Deleted  *struct {
			BaseCampPals      int
			StorageContainers int
		}
		UnlockedCount, ForgottenCount *int
		Unlocked, Skipped             []string
		Forgotten                     json.RawMessage
	}
	status := c.call(ctx, mod, path, b, &r)
	if status != OK {
		return outcome(status)
	}
	// call rejects explicit failure for every endpoint. These specific
	// endpoints report success by object or count, without a Success field.
	ok := r.Success
	note := "插件已确认"
	switch l.Kind {
	case Message:
		ok = ok && r.SentCount != nil && *r.SentCount == 1
	case Spawn, NPC:
		z := r.Summoned
		ok = z.X != nil && z.Y != nil && z.Z != nil && math.Abs(*z.X-l.Pos.X) < 0.1 && math.Abs(*z.Y-l.Pos.Y) < 0.1 && math.Abs(*z.Z-l.Pos.Z) < 0.1
		if l.Kind == NPC {
			ok = ok && z.Type == "NPC" && z.NPCID == l.ID && z.Level == l.Level
		} else {
			ok = ok && z.Type == "Pal" && (l.File != "" && z.PalTemplate == l.File || l.File == "" && z.PalID == l.ID && z.Level == l.Level)
		}
	case BanIP, UnbanIP:
		ok = ok && r.IP == private.Address
	case DeleteBase:
		ok = GUID(r.BaseCamp.ID) == GUID(l.ID) && r.Deleted != nil
	case Learn, Forget:
		n, ids := r.UnlockedCount, r.Unlocked
		all := false
		if l.Kind == Forget {
			n = r.ForgottenCount
			if l.ID == "All" && string(r.Forgotten) == `"All"` {
				all = true
			} else if json.Unmarshal(r.Forgotten, &ids) != nil {
				return outcome(Changed)
			}
		}
		ok = n != nil && *n >= 0 && (all || *n == len(ids))
		if ok && l.ID != "All" {
			got := append(slices.Clone(ids), r.Skipped...)
			want := strings.Split(l.ID, ",")
			slices.Sort(got)
			slices.Sort(want)
			ok = slices.Equal(got, want)
		}
		if ok {
			note = fmt.Sprintf("科技变更 %d 项 · 已跳过 %d 项", *n, len(r.Skipped))
		}
	}
	if !ok {
		return outcome(Changed)
	}
	return Result{"ok", note}
}
func (c *Client) GrantRelic(ctx context.Context, user string, l Line) Result {
	if !ValidAccount(user) || l.Kind != Relic || !slices.Contains(Relics, l.ID) || !validCommand(l) {
		return outcome(Invalid)
	}
	var r struct {
		Granted struct{ Relics map[string]int }
	}
	st := c.call(ctx, grant, "/give/progression/"+user, map[string]any{"Relics": map[string]int{l.ID: l.Amount}}, &r)
	if st == OK && r.Granted.Relics[l.ID] != l.Amount {
		st = Changed
	}
	return outcome(st)
}

type Issuer struct {
	Type      string
	Reason    string
	Timestamp struct{ UTC int64 }
}
type BanDetails struct {
	UserID, IP           string
	Active               bool
	BannedBy, UnbannedBy Issuer
}

func (c *Client) BanSearch(ctx context.Context, filter map[string]string) ([]BanDetails, Code) {
	q := url.Values{}
	for k, s := range filter {
		if s == "" {
			continue
		}
		if !slices.Contains([]string{"active", "entryType", "ip", "userId", "issuerType", "issuerName", "issuerIP", "reason", "q"}, k) || len(s) > 120 || strings.ContainsAny(s, "\x00\r\n") {
			return nil, Invalid
		}
		if k == "active" {
			if _, err := strconv.ParseBool(s); err != nil {
				return nil, Invalid
			}
		}
		q.Set(k, s)
	}
	var result struct {
		Banlist struct{ UserEntries, IPEntries []BanDetails }
	}
	p := "/banlist"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	status := c.call(ctx, read, p, nil, &result)
	if status != OK {
		return nil, status
	}
	if result.Banlist.UserEntries == nil && result.Banlist.IPEntries == nil {
		return nil, Changed
	}
	return append(result.Banlist.UserEntries, result.Banlist.IPEntries...), status
}
