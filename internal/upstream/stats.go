package upstream

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Fields map[string]string

var safeField = regexp.MustCompile(`^[\p{L}0-9_\- /\[\]]{1,300}$`)
var fieldRisk = regexp.MustCompile(`(?i)(?:^ip$|_ip$|user_?id|container_?id|(?:^|[ _/\-]|player|owner|guild|user|member|account|container|base|character|instance|session|unique|pal)(?:uid|uuid|guid)(?:$|[ _/\-])|token|secret|password|steam_|gdk_|epic_|^(?:[0-9a-f]{8}-)?[0-9a-f-]{22,}$)`)

func (f *Fields) UnmarshalJSON(b []byte) error {
	var value any
	if err := json.Unmarshal(b, &value); err != nil {
		return err
	}
	*f = toFields(value)
	return nil
}
func toFields(value any) Fields {
	out := Fields{}
	var add func(string, any, int)
	add = func(key string, v any, n int) {
		if n > 6 || len(out) >= 4096 || len(key) > 320 {
			return
		}
		switch q := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(q))
			for k := range q {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if !safeField.MatchString(k) || fieldRisk.MatchString(k) {
					continue
				}
				next := k
				if key != "" {
					next = key + " / " + k
				}
				add(next, q[k], n+1)
			}
		case []any:
			for i, x := range q {
				add(fmt.Sprintf("%s [%d]", key, i+1), x, n+1)
			}
		case string:
			out[key] = Clean(q, 120)
		case int:
			out[key] = strconv.Itoa(q)
		case float64:
			out[key] = strconv.FormatFloat(q, 'f', -1, 64)
		case bool:
			if q {
				out[key] = "是"
			} else {
				out[key] = "否"
			}
		}
	}
	add("", value, 0)
	return out
}
func (c *pet) UnmarshalJSON(b []byte) error {
	type raw pet
	var x raw
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	var data map[string]any
	if err := json.Unmarshal(b, &data); err != nil {
		return err
	}
	if x.PalID == "" {
		x.PalID, _ = data["pal_id"].(string)
		if x.PalID == "" {
			x.PalID, _ = data["npc_id"].(string)
		}
	}
	*c = pet(x)
	keep := map[string]any{}
	for _, key := range strings.Fields("UniqueNPCID SkinId Gender Exp Shiny PartnerSkillLevel CondensedPals UnusedStatusPoints FriendshipPoints PhysicalHealth WorkerSick ImportedCharacter HP MP SP Shield Hunger MaxHunger SAN Support CraftSpeed PalSouls IVs ActiveSkills LearntSkills ExtraWorkSuitabilities DisableWorkPreferences team_slot_index page slot base_camp_slot_index skin_id gender shiny phisical_health physical_health worker_sick san imported friendship active_skills learnt_skills") {
		if z, ok := data[key]; ok {
			keep[key] = z
		}
	}
	c.Attributes = toFields(keep)
	return nil
}
func palRow(group string, pal pet) Row {
	notes := []string{Clean(pal.Nickname, 32)}
	for _, id := range pal.Passives {
		n := nameOf("trait", id)
		if n == "未收录" {
			n += " · " + Clean(id, 72)
		}
		notes = append(notes, n)
	}
	return Row{Group: group, Name: nameOf("pal", pal.PalID), ID: Clean(pal.PalID, 96), Count: pal.Level, Note: strings.TrimSpace(strings.Join(notes, " ")), Attributes: pal.Attributes}
}

type workers []Row

func (w *workers) UnmarshalJSON(b []byte) error {
	*w = nil
	var bag map[string]pet
	if json.Unmarshal(b, &bag) != nil {
		var ls []json.RawMessage
		if err := json.Unmarshal(b, &ls); err != nil {
			return err
		}
		for _, data := range ls {
			var p pet
			if err := json.Unmarshal(data, &p); err != nil {
				return err
			}
			if p.PalID != "" {
				*w = append(*w, palRow("据点", p))
				continue
			}
			// Camp marshals the normalized rows, not the upstream pet shape.
			var row Row
			if json.Unmarshal(data, &row) == nil && row.Group == "据点" && SafeID.MatchString(row.ID) {
				row.Name = nameOf("pal", row.ID)
				row.Note = Clean(row.Note, 480)
				*w = append(*w, row)
			}
		}
	}
	for _, p := range bag {
		if p.PalID != "" {
			*w = append(*w, palRow("据点", p))
		}
	}
	sort.Slice(*w, func(i, j int) bool { return (*w)[i].ID < (*w)[j].ID })
	return nil
}
