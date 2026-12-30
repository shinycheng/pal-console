package upstream

import (
	"context"
	"regexp"
)

const (
	Item     = "item"
	Pal      = "pal"
	Template = "template"
	Egg      = "egg"
	EXP      = "exp"
	Tech     = "tech"
	Ancient  = "ancient"
	Announce = "announce"
	Save     = "save"
	Kick     = "kick"
	Ban      = "ban"
	Unban    = "unban"
)

var Permission = map[string]string{
	Item: "REST.Items.Give", Pal: "REST.Pals.Give", Template: "REST.PalTemplates.Give",
	Egg: "REST.PalEggs.Give", EXP: "REST.Progression.Give", Tech: "REST.Progression.Give", Ancient: "REST.Progression.Give",
	Announce: "Pocketpair /announce", Save: "Pocketpair /save", Kick: "REST.Punishments.Kick", Ban: "REST.Punishments.Ban", Unban: "REST.Punishments.Unban",
}
var progress = map[string]string{EXP: "EXP", Tech: "TechnologyPoints", Ancient: "AncientTechnologyPoints"}

func Official(k string) bool   { return k == Announce || k == Save }
func Moderation(k string) bool { return k == Kick || k == Ban || k == Unban }
func Reward(k string) bool {
	return !Official(k) && !Moderation(k) && !Advanced(k) && Permission[k] != ""
}

type Line struct {
	Pos     *Options `json:"pos,omitempty"`
	Vault   string   `json:"vault,omitempty"`
	SealID  string   `json:"sealId,omitempty"`
	Kind    string   `json:"kind"`
	ID      string   `json:"id,omitempty"`
	Amount  int      `json:"amount"`
	Level   int      `json:"level,omitempty"`
	Species string   `json:"species,omitempty"`
	File    string   `json:"file,omitempty"`
	Text    string   `json:"text,omitempty"`
}

var safeFile = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}\.json$`)

func SafeFile(name string) bool { return safeFile.MatchString(name) }

type Result struct{ State, Reason string }

func outcome(code Code) Result {
	switch code {
	case OK:
		return Result{"ok", "上游已确认"}
	case Invalid, Off, Denied, Capacity, Auth, Forbidden, Cors, Rejected, Cert:
		return Result{"rejected", code.Text()}
	default:
		return Result{"unknown", code.Text() + "，请核实后对账"}
	}
}

// Execute sends one immutable line. An unexpected status or count is never retryable.
func (c *Client) Execute(ctx context.Context, user string, l Line) Result {
	if l.Amount < 1 {
		return outcome(Invalid)
	}
	if l.Kind == Relic {
		return c.GrantRelic(ctx, user, l)
	}
	if Advanced(l.Kind) {
		return c.Advanced(ctx, user, l, Secure{})
	}
	if Official(l.Kind) {
		body := map[string]string{}
		if l.Kind == Announce {
			body["message"] = l.Text
		}
		return outcome(c.call(ctx, game, "/"+l.Kind, body, nil))
	}
	if !ValidAccount(user) {
		return outcome(Invalid)
	}
	if Moderation(l.Kind) {
		body := map[string]any{"Reason": l.Text}
		if l.Kind == Ban {
			body["IP"] = false
		}
		var res struct {
			Success bool
			UserID  string
			IP      bool
		}
		code := c.call(ctx, mod, "/"+l.Kind+"/"+user, body, &res)
		if code == OK && (!res.Success || res.UserID != user || res.IP) {
			code = Changed
		}
		return outcome(code)
	}
	path, field := "", ""
	body := map[string]any{}
	switch l.Kind {
	case Item:
		path, field = "items", "Items"
		body[field] = []any{map[string]any{"ItemID": l.ID, "Count": l.Amount}}
	case Pal:
		path, field = "pals", "Pals"
		body[field] = []any{map[string]any{"PalID": l.ID, "Level": l.Level}}
	case Template:
		if !SafeFile(l.File) {
			return outcome(Invalid)
		}
		path, field = "paltemplate", "PalTemplates"
		body[field] = []string{l.File}
	case Egg:
		path, field = "paleggs", "PalEggs"
		egg := map[string]any{"EggID": l.ID}
		if (l.Species == "") == (l.File == "") {
			return outcome(Invalid)
		}
		if l.File != "" {
			if !SafeFile(l.File) {
				return outcome(Invalid)
			}
			egg["PalTemplate"] = l.File
		} else {
			egg["PalID"] = l.Species
			egg["Level"] = l.Level
		}
		body[field] = []any{egg}
	case EXP, Tech, Ancient:
		path, field = "progression", progress[l.Kind]
		body[field] = l.Amount
	default:
		return outcome(Invalid)
	}
	var res struct{ Granted map[string]int }
	code := c.call(ctx, grant, "/give/"+path+"/"+user, body, &res)
	if code == OK && res.Granted[field] != l.Amount {
		code = Changed
	}
	return outcome(code)
}
