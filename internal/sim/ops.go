package sim

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"palconsole/internal/ops"
	"sort"
	"strings"
	"time"
)

func (s *Server) Local(j ops.Job, user string) ops.Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.localDocs == nil {
		s.localDocs = map[string][]byte{
			"config/Config.json":     []byte(`{"version":"1.10.2","logChat":false,"useWhitelist":false,"useAdminWhitelist":true,"adminAutoLogin":false,"damageCheatDetectionEnabled":true,"staminaCheatDetectionEnabled":true,"adminIPs":["127.0.0.1"],"MOTD":["欢迎来到风栖岛"]}`),
			"config/WhiteList.json":  []byte("[]"),
			"templates/Example.json": []byte(`{"PalID":"SheepBall","Level":10}`),
		}
	}
	rev := func(v []byte) string { return fmt.Sprintf("%x", sha256.Sum256(v)) }
	key := j.Category + "/" + j.Name
	switch j.Action {
	case "commands":
		return ops.OK(obj{"commands": ops.Commands, "supported": map[string]int{"getrconcmds": 0}})
	case "logs":
		return ops.OK(obj{"files": []ops.Resource{{Name: "demo.log", Category: "main"}}, "name": "demo.log", "category": "main", "lines": []string{"[info] 演练日志", "[info] PalDefender 演练已就绪"}})
	case "status":
		return ops.OK(obj{"state": "ready", "age": 12, "fps": 59, "at": time.Now().Unix(), "history": []obj{{"at": time.Now().Unix(), "event": "probe", "state": "ready", "age": 12}}})
	case "documents":
		out := []ops.Resource{}
		for k, b := range s.localDocs {
			cat, n, _ := strings.Cut(k, "/")
			out = append(out, ops.Resource{Name: n, Category: cat, Bytes: int64(len(b))})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return ops.OK(out)
	case "document":
		if raw, ok := s.localDocs[key]; ok {
			return ops.OK(ops.Resource{Name: j.Name, Category: j.Category, Data: json.RawMessage(raw), Revision: rev(raw)})
		}
	case "write":
		if !j.ValidFile() {
			return ops.Refuse("文档格式不正确")
		}
		b, exists := s.localDocs[key]
		if exists && rev(b) != j.Revision || !exists && j.Revision != "new" {
			return ops.Refuse("演练配置已变化")
		}
		s.localDocs[key] = j.Data
		return ops.Reply{Result: "ok", Note: "已保存演练文档"}
	case "rcon":
		_, sp, e := ops.Build(j, user)
		if e != nil {
			return ops.Refuse(e.Error())
		}
		if sp.Query {
			return ops.OK(obj{"output": "演练 · " + sp.Title + " · 模拟结果"})
		}
		return ops.Reply{Result: "ok", Note: "演练 · " + sp.Title}
	}
	return ops.Refuse("模拟操作不可用")
}
func (s *Server) manage(route string, d obj) (obj, bool) {
	if s.addrBans == nil {
		s.addrBans = map[string]int64{}
	}
	if s.removals == nil {
		s.removals = map[string]bool{}
	}
	switch route {
	case "summon/pal", "summon/npc":
		d["Type"] = "Pal"
		if route == "summon/npc" {
			d["Type"] = "NPC"
		}
		return obj{"Summoned": d}, true
	case "Broadcast", "Alert", "ReloadConfig":
		return obj{"Success": true}, true
	case "SendPlayerMessage":
		return obj{"Success": true, "SentCount": 1}, true
	}
	action, id, _ := strings.Cut(route, "/")
	switch action {
	case "deletebase":
		if s.removals[id] {
			return nil, false
		}
		s.removals[id] = true
		return obj{"BaseCamp": obj{"Id": id}, "Deleted": obj{"BaseCampPals": 3, "StorageContainers": 2}}, true
	case "banip", "unbanip":
		if action == "banip" {
			s.addrBans[id] = time.Now().Unix()
		} else {
			delete(s.addrBans, id)
		}
		return obj{"Success": true, "IP": id}, true
	case "learntech", "forgettech":
		var tech map[string]bool
		for i := range s.chars {
			if User(i) == id && s.online(i) {
				tech = s.chars[i].techIDs
			}
		}
		if tech == nil {
			return nil, false
		}
		var ids []string
		switch u := d["Technology"].(type) {
		case string:
			if u == "All" {
				if action == "forgettech" {
					n := len(tech)
					clear(tech)
					return obj{"Forgotten": "All", "ForgottenCount": n}, true
				}
				ids = []string{"PalSphere", "NewRecipe", "Technology_ElecBaton"}
			} else {
				ids = []string{u}
			}
		case []any:
			for _, v := range u {
				if z, ok := v.(string); ok {
					ids = append(ids, z)
				}
			}
		}
		changed, skipped := []string{}, []string{}
		for _, x := range ids {
			if (action == "learntech") == tech[x] {
				skipped = append(skipped, x)
				continue
			}
			if action == "learntech" {
				tech[x] = true
			} else {
				delete(tech, x)
			}
			changed = append(changed, x)
		}
		key := "Unlocked"
		if action == "forgettech" {
			key = "Forgotten"
		}
		return obj{key: changed, key + "Count": len(changed), "Skipped": skipped}, true
	}
	return nil, false
}
