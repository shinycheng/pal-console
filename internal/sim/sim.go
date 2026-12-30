// Package sim provides an isolated, in-memory training world.
// Its transport never dials a socket or follows a configured URL.
package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"palconsole/internal/upstream"
	"strings"
	"sync"
	"time"
)

type obj = map[string]any

const BaseWorld = "782f80a9c82c427e9de5752dae173beb"
const GuildID = "7af4b12b-2977-4abf-964b-a3d04207978c"

var names = []string{"栗子", "栗子", "山野旅人", "米露", "逐光者", "长夏", "江南", "团子"}

type character struct {
	coins, exp, tech, ancient int
	items                     map[string]int
	relics                    map[string]int
	techIDs                   map[string]bool
	pals                      map[string]obj
}
type Server struct {
	mu        sync.Mutex
	faults    string
	world     string
	started   int64
	chars     []character
	banned    map[string]int64
	kicked    map[string]bool
	calls     map[string]int
	localDocs map[string][]byte
	addrBans  map[string]int64
	removals  map[string]bool
}

func New() *Server {
	s := &Server{world: BaseWorld, started: time.Now().Unix(), banned: map[string]int64{}, kicked: map[string]bool{}, calls: map[string]int{}}
	for i := range names {
		s.chars = append(s.chars, character{exp: 24500 + i*210, tech: 10 + i, ancient: 3, relics: map[string]int{}, techIDs: map[string]bool{"PalSphere": true, "NewRecipe": true}, items: map[string]int{"Money": 250 + i*100, "Wood": 42, "PalSphere": 20}, pals: map[string]obj{"1": {"PalID": "SheepBall", "Level": 10, "Nickname": "雪球", "Gender": "Female", "Shiny": true, "HP": 1280, "SAN": 95, "IVs": obj{"HP": 82, "Attack": 79}, "ActiveSkills": []string{"AirCanon"}, "Passives": []string{"Legend"}}}})
	}
	return s
}
func Config() upstream.Config {
	return upstream.Config{Game: "http://training.invalid/v1/api", Plugin: "http://training.invalid/v1/pdapi", Origin: "http://training.invalid", Keys: upstream.Credentials{Game: "training-game", Read: "training-read", Grant: "training-grant", Mod: "training-mod"}}
}
func (s *Server) Set(f string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch f {
	case "normal", "empty", "offline", "join", "partial", "badgame", "badplugin", "badversion", "denied", "lost", "capacity", "unready", "wrongid", "badcount", "notoken", "origin", "schemachange", "delay", "baditem", "badshape", "duplicate", "restart", "otherworld", "missing", "disconnect", "noinfo", "oldgame":
		s.faults = f
		s.world = BaseWorld
		if f == "otherworld" {
			s.world = "1c5f4d037ea242db92947492b542b518"
		}
		return true
	}
	return false
}
func (s *Server) Fault() string { s.mu.Lock(); defer s.mu.Unlock(); return s.faults }
func (s *Server) Count(method, path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[method+" "+path]
}
func User(i int) string { return fmt.Sprintf("steam_7656119800000%04d", 1234+i) }
func UID(i int) string  { return fmt.Sprintf("%08x-6a71-42b5-9955-f9648578d18f", 1024+i) }
func (s *Server) online(i int) bool {
	return s.faults != "empty" && !(s.faults == "offline" && i == 1) && (i < 5 || i == 5 && s.faults == "join") && s.banned[User(i)] == 0 && !s.kicked[User(i)]
}
func gamePlayer(i int) obj {
	return obj{"playerId": upstream.GUID(UID(i)), "name": names[i], "userId": User(i), "level": 42 - i*3, "accountName": "test", "ip": "192.0.2.33", "ping": 22 + i*6}
}
func (s *Server) pdPlayer(i int) obj {
	status := "Offline"
	if s.online(i) {
		status = "Online"
	}
	uid := UID(i)
	if s.faults == "wrongid" && i == 1 {
		uid = UID(32)
	}
	if s.faults == "unready" && i == 1 {
		uid = strings.Repeat("0", 32)
	}
	return obj{"UserId": User(i), "PlayerUID": uid, "IP": "192.0.2.33", "Name": names[i], "GuildName": "风铃营地", "GuildUUID": GuildID, "Status": status, "MapLocation": obj{"x": 12*i - 72, "y": 64*i - 321}}
}
func (s *Server) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Body != nil {
		defer r.Body.Close()
	}
	h := http.Header{"Content-Type": []string{"application/json"}}
	respond := func(status int, data any) (*http.Response, error) {
		b, _ := json.Marshal(data)
		if data == nil {
			b = nil
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(bytes.NewReader(b)), Request: r}, nil
	}
	ok := func(data any) (*http.Response, error) { return respond(200, data) }
	bad := func(status int, code string) (*http.Response, error) {
		return respond(status, obj{"Error": obj{"Code": code, "Message": "sensitive sample never shown"}})
	}
	f := s.faults
	path := r.URL.Path
	s.calls[r.Method+" "+path]++
	game := strings.HasPrefix(path, upstream.GameRoot+"/")
	if f == "disconnect" || game && f == "badgame" || !game && f == "badplugin" {
		return nil, io.ErrUnexpectedEOF
	}
	if f == "delay" {
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(110 * time.Millisecond):
		}
	}
	if game {
		u, p, _ := r.BasicAuth()
		if u != "admin" || p != Config().Keys.Game {
			return bad(401, "AUTH")
		}
	} else {
		if f == "origin" || r.Header.Get("Origin") != Config().Origin {
			return bad(403, "ORIGIN_NOT_ALLOWED")
		}
		key := Config().Keys.Read
		if r.Method == "POST" {
			key = Config().Keys.Mod
			if strings.Contains(path, "/give/") {
				key = Config().Keys.Grant
			}
		}
		if f == "notoken" || r.Header.Get("Authorization") != "Bearer "+key {
			return bad(401, "INVALID_TOKEN")
		}
	}
	if f == "missing" {
		return bad(404, "NO_ROUTE")
	}
	if f == "denied" && !game && (r.Method == "POST" || path != "/v1/pdapi/players" && path != "/v1/pdapi/version") {
		return bad(403, "MISSING_PERMISSION")
	}
	online := []obj{}
	for i := range names {
		if s.online(i) {
			online = append(online, gamePlayer(i))
		}
	}
	if f == "duplicate" {
		online = append(online, gamePlayer(0))
	}
	if r.Method == "GET" {
		switch path {
		case "/v1/api/info":
			if f == "noinfo" {
				return bad(503, "ERROR")
			}
			version := "v" + upstream.GameVersion
			if f == "oldgame" {
				version = "v0.4"
			}
			return ok(obj{"version": version, "servername": "风栖岛 · 演练世界", "worldguid": s.world, "description": "not for output"})
		case "/v1/api/metrics":
			t := time.Now().Unix()
			return ok(obj{"serverfps": 59 - t%4, "serverfpsaverage": 57.7, "currentplayernum": len(online), "maxplayernum": 32, "serverframetime": 16.72, "days": 283, "basecampnum": 3, "uptime": t - s.started + 97001})
		case "/v1/api/players":
			if f == "schemachange" {
				return ok(obj{"newList": online})
			}
			return ok(obj{"players": online})
		case "/v1/pdapi/players":
			known := []obj{}
			for i := range names {
				known = append(known, s.pdPlayer(i))
			}
			return ok(obj{"Meta": obj{"PlayerCount": len(known), "OnlineCount": len(online)}, "Players": known})
		case "/v1/pdapi/version":
			patch := 2
			if f == "badversion" {
				patch = 99
			}
			return ok(obj{"Version": obj{"Version": fmt.Sprintf("1.10.%d", patch), "Major": 1, "Minor": 10, "Patch": patch, "Build": 228, "Beta": false}})
		case "/v1/pdapi/banlist":
			entries := []obj{}
			for u, t := range s.banned {
				entries = append(entries, obj{"UserId": u, "Active": true, "BannedBy": obj{"NameValue": "secret sample", "IP": "192.0.2.50", "Timestamp": obj{"UTC": t}}})
			}
			ips := []obj{}
			for ip, at := range s.addrBans {
				ips = append(ips, obj{"IP": ip, "Active": true, "BannedBy": obj{"Type": "rest", "Reason": "测试", "Timestamp": obj{"UTC": at}}})
			}
			if r.URL.Query().Get("active") == "false" {
				entries = []obj{}
				ips = []obj{}
			}
			return ok(obj{"Banlist": obj{"UserEntries": entries, "IPEntries": ips}})
		case "/v1/pdapi/guilds", "/v1/pdapi/guild/" + GuildID:
			camps := []obj{}
			for i := 0; i < 5; i++ {
				x, y := (i*i*31)%283-171, 42*i-209
				cid := fmt.Sprintf("10101010-1111-2222-3333-%012d", i+1)
				if s.removals[cid] {
					continue
				}
				camps = append(camps, obj{"id": cid, "state": "Active", "level": 15 + i, "map_pos": obj{"x": x, "y": y}, "world_pos": obj{"x": x*500 - 13000, "y": -y*400 + 8000}})
			}
			g := obj{"name": "风铃营地", "admin": obj{"name": "山野旅人"}, "Level": 20, "member_count": len(names), "camps": camps}
			if strings.HasSuffix(path, "guilds") {
				return ok(obj{"Meta": obj{"GuildCount": 1}, "Guilds": obj{GuildID: g}})
			}
			members := []obj{}
			for i, name := range names {
				members = append(members, obj{"player_name": name, "status": s.pdPlayer(i)["Status"]})
			}
			g["members"] = members
			g["items"] = obj{"current": 1, "max": 16, "0": obj{"item_id": "Money", "count": 200}}
			g["laboratory"] = obj{"current_research": "Making", "work_amount": 49, "required_work_amount": 100, "percentage": 49}
			g["expeditions"] = obj{"finished": 2, "missions": []string{"Mine"}}
			return ok(obj{"Guild": g})
		}
	}
	if game && r.Method == "POST" && (path == "/v1/api/save" || path == "/v1/api/announce") {
		if f == "lost" {
			return nil, io.ErrUnexpectedEOF
		}
		return ok(nil)
	}
	if r.Method == "POST" && !game && !strings.HasPrefix(path, "/v1/pdapi/give/") && !strings.HasPrefix(path, "/v1/pdapi/kick/") && !strings.HasPrefix(path, "/v1/pdapi/ban/") && !strings.HasPrefix(path, "/v1/pdapi/unban/") {
		var data obj
		if json.NewDecoder(r.Body).Decode(&data) != nil {
			return bad(400, "INVALID_JSON")
		}
		ret, valid := s.manage(strings.TrimPrefix(path, "/v1/pdapi/"), data)
		if !valid {
			return bad(400, "INVALID_REQUEST")
		}
		if f == "lost" {
			return nil, io.ErrUnexpectedEOF
		}
		return ok(ret)
	}
	parts := strings.Split(path, "/")
	if len(parts) < 5 {
		return bad(404, "MISSING")
	}
	user := parts[len(parts)-1]
	i := -1
	for j := range names {
		if user == User(j) {
			i = j
		}
	}
	if i < 0 {
		return bad(400, "PLAYER_NOT_FOUND")
	}
	c := &s.chars[i]
	if r.Method == "GET" {
		if f == "baditem" {
			return bad(503, "UNAVAILABLE")
		}
		meta := obj{"PlayerUID": UID(i), "Player": user}
		switch parts[3] {
		case "player":
			return ok(obj{"Player": s.pdPlayer(i)})
		case "items":
			if f == "badshape" {
				return ok(obj{"Meta": meta, "Inventory": obj{}})
			}
			slots := obj{}
			for id, n := range c.items {
				slots[fmt.Sprint(len(slots))] = obj{"ItemID": id, "Count": n}
			}
			return ok(obj{"Meta": meta, "Inventory": obj{"Items": obj{"UsedSlots": len(slots), "MaxSlots": 42, "FreeSlots": 42 - len(slots), "Available": true, "Slots": slots}}})
		case "pals":
			meta["TeamCount"] = len(c.pals)
			meta["PalboxCount"] = 0
			return ok(obj{"Meta": meta, "Pals": obj{"Team": c.pals, "Palbox": obj{}, "BaseCamps": []any{obj{"pals": obj{"dummy": obj{"PalID": "SheepBall", "Nickname": "搬运工", "Level": 12}}}}}})
		case "techs":
			ids := []string{}
			for k := range c.techIDs {
				ids = append(ids, k)
			}
			meta["UnlockedCount"] = len(ids)
			return ok(obj{"Meta": meta, "Techs": obj{"Unlocked": ids}})
		case "progression":
			return ok(obj{"Meta": meta, "Progression": obj{"Player": obj{"level": 42 - i*3, "exp": c.exp, "unusedStatusPoints": 2}, "Currencies": obj{"technologyPoints": c.tech, "ancientTechnologyPoints": c.ancient, "relics": c.relics}, "Bosses": obj{"totalBossDefeatCount": 2}, "Captures": obj{"palCaptureCounts": obj{"SheepBall": 4}}, "Activities": obj{"normalDungeonClearCount": 3}}})
		}
	}
	if r.Method != "POST" {
		return bad(404, "MISSING")
	}
	var d struct {
		Items []struct {
			ItemID string
			Count  int
		}
		Pals []struct {
			PalID string
			Level int
		}
		PalTemplates                                   []string
		PalEggs                                        []obj
		EXP, TechnologyPoints, AncientTechnologyPoints int
		Relics                                         map[string]int
		IP                                             bool
		Reason                                         string
	}
	if json.NewDecoder(r.Body).Decode(&d) != nil {
		return bad(400, "INVALID_JSON")
	}
	if parts[3] != "unban" && !s.online(i) {
		return bad(400, "PLAYER_OFFLINE")
	}
	if parts[3] != "give" {
		switch parts[3] {
		case "kick":
			s.kicked[user] = true
		case "ban":
			if d.IP {
				return bad(400, "INVALID_REQUEST")
			}
			s.banned[user] = time.Now().Unix()
		case "unban":
			delete(s.banned, user)
		default:
			return bad(404, "MISSING")
		}
		if f == "lost" {
			return nil, io.ErrUnexpectedEOF
		}
		return ok(obj{"Success": true, "UserId": user, "IP": false})
	}
	if f == "capacity" || f == "partial" && i == 1 {
		return bad(400, "VALIDATION_FAILED")
	}
	granted := map[string]int{}
	switch parts[4] {
	case "items":
		for _, a := range d.Items {
			c.items[a.ItemID] += a.Count
			granted["Items"] += a.Count
		}
	case "pals":
		for _, p := range d.Pals {
			c.pals[fmt.Sprint(len(c.pals)+1)] = obj{"PalID": p.PalID, "Level": p.Level}
			granted["Pals"]++
		}
	case "paltemplate":
		granted["PalTemplates"] = len(d.PalTemplates)
	case "paleggs":
		granted["PalEggs"] = len(d.PalEggs)
	case "progression":
		c.exp += d.EXP
		c.tech += d.TechnologyPoints
		c.ancient += d.AncientTechnologyPoints
		if len(d.Relics) > 0 {
			for k, v := range d.Relics {
				c.relics[k] += v
			}
			if f == "lost" {
				return nil, io.ErrUnexpectedEOF
			}
			return ok(obj{"Granted": obj{"Relics": d.Relics}})
		}
		granted = map[string]int{"EXP": d.EXP, "TechnologyPoints": d.TechnologyPoints, "AncientTechnologyPoints": d.AncientTechnologyPoints}
	default:
		return bad(404, "MISSING")
	}
	if f == "lost" {
		return nil, io.ErrUnexpectedEOF
	}
	if f == "badcount" {
		granted = map[string]int{}
	}
	return ok(obj{"Granted": granted})
}
