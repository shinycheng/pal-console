// Package ops defines the narrow local protocol shared by Pal Guard and the
// owner UI. The caller never supplies a host, shell command or arbitrary path.
package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

type Field struct {
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Optional bool   `json:"optional,omitempty"`
}
type Spec struct {
	Key     string  `json:"key"`
	Command string  `json:"command"`
	Title   string  `json:"title"`
	Group   string  `json:"group"`
	Target  string  `json:"target,omitempty"`
	Fields  []Field `json:"fields"`
	Query   bool    `json:"query"`
}
type Job struct {
	Action   string          `json:"action"`
	Name     string          `json:"name,omitempty"`
	Category string          `json:"category,omitempty"`
	Args     []string        `json:"args,omitempty"`
	Revision string          `json:"revision,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
}
type Call struct {
	World   string `json:"world"`
	Job     Job    `json:"job"`
	Account string `json:"account,omitempty"`
}
type Reply struct {
	Result string          `json:"result"`
	Note   string          `json:"note,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
}

func OK(v any) Reply {
	b, e := json.Marshal(v)
	if e != nil {
		return Refuse("数据格式异常")
	}
	return Reply{Result: "ok", Body: b}
}
func Refuse(note string) Reply  { return Reply{Result: "rejected", Note: note} }
func Unknown(note string) Reply { return Reply{Result: "unknown", Note: note} }
func arg(v string) Field {
	kind, title, _ := strings.Cut(v, ":")
	return Field{title, strings.TrimSuffix(kind, "?"), strings.HasSuffix(kind, "?")}
}
func spec(key, title, group, target string, read bool, params ...string) Spec {
	cmd, _, _ := strings.Cut(key, ".")
	s := Spec{key, cmd, title, group, target, []Field{}, read}
	for _, v := range params {
		s.Fields = append(s.Fields, arg(v))
	}
	return s
}

var Commands = []Spec{
	spec("getrconcmds", "可用的 RCON 命令", "查询", "", true),
	spec("version", "游戏与插件版本", "查询", "", true),
	spec("iwantplayerlist", "读取玩家名单", "查询", "", true),
	spec("getpos", "获取玩家坐标", "查询", "online", true),
	spec("getip", "查询来源 IP（仅本次显示）", "查询", "online", true),
	spec("gettechids", "可用科技 ID", "查询", "", true),
	spec("getskinids", "可用皮肤 ID", "查询", "", true),
	spec("whitelist_get", "入服白名单", "查询", "", true),
	spec("findunusedbases", "查找闲置据点", "据点", "", true, "basefilter:筛选条件", "days?:离线天数", "builds?:最大建筑数"),
	spec("findbases", "查找据点（快捷命令）", "据点", "", true, "basefilter:筛选条件", "days?:离线天数", "builds?:最大建筑数"),
	spec("getnearestbase", "查询最近据点", "据点", "", true, "coord:X", "coord:Y", "coord:Z"),
	spec("killnearestbase", "删除指定坐标最近的据点", "据点", "", false, "coord:X", "coord:Y", "coord:Z"),
	spec("settime", "调整游戏时间", "世界", "", false, "hour:小时 0–23 或 day、night"),
	spec("setting.list", "浏览临时世界设置", "世界", "", true, "symbol?:名称筛选"),
	spec("setting.get", "查看临时设置", "世界", "", true, "symbol:设置名"),
	spec("setting.set", "修改临时设置", "世界", "", false, "symbol:设置名", "mode:操作", "value:新值或增量"),
	spec("setadmin", "切换临时管理员状态", "玩家", "online", false),
	spec("addadminip", "添加单一管理员地址", "玩家", "", false, "ip:独立管理员 IPv4"),
	spec("whitelist_add", "允许账号入服", "玩家", "known", false),
	spec("whitelist_remove", "移除入服许可", "玩家", "known", false),
	spec("tp", "传送玩家到坐标", "玩家", "online", false, "coord:X", "coord:Y", "coord?:Z"),
	spec("tp.player", "传送到另一名玩家", "玩家", "online", false, "account:目的玩家账号 ID"),
	spec("renameplayer", "修改角色昵称", "玩家", "online", false, "nickname:新昵称"),
	spec("givestats", "增减剩余属性点", "玩家", "online", false, "delta:数量（可为负）"),
	spec("setguildleader", "转让公会会长", "玩家", "online", false),
	spec("delitem", "扣除指定物品", "物资", "online", false, "symbol:物品 ID", "amount:数量"),
	spec("delitems", "批量扣除物品", "物资", "online", false, "items:物品ID:数量，空格分隔"),
	spec("clearinv", "清空指定物品栏", "物资", "online", false, "containers:物品栏（多个用空格分隔）"),
	spec("deletepals", "按条件移除帕鲁", "物资", "online", false, "palfilter:过滤条件，至少一种筛选", "limit:最多移除数"),
	spec("exportpals", "导出玩家帕鲁到游戏服", "物资", "known", false),
	spec("exportguilds", "导出公会到游戏服", "据点", "", false),
	spec("summon", "启动已配置的召唤活动", "召唤", "", false, "filename:活动文件名"),
	spec("spawnpal", "指定位置生成帕鲁", "召唤", "", false, "symbol:帕鲁 ID", "coord:X", "coord:Y", "coord:Z", "level:等级"),
	spec("spawnpal_ex", "增强生成帕鲁", "召唤", "", false, "symbol:帕鲁 ID", "coord:X", "coord:Y", "coord:Z", "level:等级"),
	spec("spawnnpc", "指定位置生成 NPC", "召唤", "", false, "symbol:NPC ID", "coord:X", "coord:Y", "coord:Z", "level:等级"),
	spec("spawnpal_j", "按游戏模板生成", "召唤", "", false, "filename:模板文件名", "coord:X", "coord:Y", "coord:Z"),
	spec("spawnpal_ex_j", "按游戏模板增强生成", "召唤", "", false, "filename:模板文件名", "coord:X", "coord:Y", "coord:Z"),
}

func Find(k string) (Spec, bool) {
	for _, v := range Commands {
		if k == v.Key {
			return v, true
		}
	}
	return Spec{}, false
}

var symbol = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$`)
var fileRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}\.json$`)
var account = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{1,14}_[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,110}$`)
var decimal = regexp.MustCompile(`^-?[0-9]{1,8}(\.[0-9]{1,6})?$`)
var nickname = regexp.MustCompile(`^[\p{L}\p{N}_ -]{1,24}$`)
var counts = regexp.MustCompile(`^[A-Za-z0-9_-]{1,96}(:[1-9][0-9]{0,5})?$`)
var palFilter = regexp.MustCompile(`(?i)^((ID|Passives) [a-z0-9_-]+(,[a-z0-9_-]+)*|Nick [\p{L}\p{N}_-]{1,24}|Gender (male|female)|(Rank|Level)(=|!=|<|>|>=|<=)[0-9]{1,3}|Lucky (true|false))( ((ID|Passives) [a-z0-9_-]+(,[a-z0-9_-]+)*|Nick [\p{L}\p{N}_-]{1,24}|Gender (male|female)|(Rank|Level)(=|!=|<|>|>=|<=)[0-9]{1,3}|Lucky (true|false)))*$`)

func member(s string, values ...string) bool {
	for _, v := range values {
		if s == v {
			return true
		}
	}
	return false
}
func Addr(s string) bool {
	a, e := netip.ParseAddr(s)
	return e == nil && a.Is4() && a.IsGlobalUnicast() && !a.IsLoopback() && !a.IsLinkLocalUnicast() && a.String() == s
}
func PublicAdmin(s string) bool {
	a, e := netip.ParseAddr(s)
	if e != nil || !Addr(s) || a.IsPrivate() || strings.HasSuffix(s, ".0") || strings.HasSuffix(s, ".255") {
		return false
	}
	for _, prefix := range []string{"0.0.0.0/8", "100.64.0.0/10", "198.18.0.0/15", "240.0.0.0/4"} {
		if netip.MustParsePrefix(prefix).Contains(a) {
			return false
		}
	}
	return true
}
func format(kind, v string) (string, bool) {
	if len(v) > 440 || v == "" || strings.TrimSpace(v) != v || strings.ContainsAny(v, "\x00\r\n\t;\"'\\/|&`$") {
		return "", false
	}
	integer := func(start, end int) bool {
		n, e := strconv.Atoi(v)
		return e == nil && n >= start && n <= end && strconv.Itoa(n) == v
	}
	switch kind {
	case "symbol":
		return v, symbol.MatchString(v)
	case "account":
		return v, account.MatchString(v) && !strings.Contains(v, "..")
	case "nickname":
		return "\"" + v + "\"", nickname.MatchString(v)
	case "coord":
		return v, decimal.MatchString(v)
	case "days":
		return "days=" + v, integer(0, 100000)
	case "builds":
		return "builds<=" + v, integer(0, 1000000)
	case "hour":
		return v, integer(0, 23) || member(v, "day", "night")
	case "level":
		return v, integer(1, 65)
	case "limit":
		return "Limit " + v, integer(1, 999)
	case "delta":
		return v, integer(-100000, 100000) && v != "0"
	case "amount":
		return v, integer(1, 1000000)
	case "basefilter":
		return v, member(v, "empty", "inactive", "unused", "all")
	case "mode":
		return v, member(v, "set", "add", "sub")
	case "value":
		return v, decimal.MatchString(v) || symbol.MatchString(v)
	case "ip":
		return v, PublicAdmin(v)
	case "filename":
		return v, fileRE.MatchString(v)
	case "items", "containers":
		args := strings.Fields(v)
		if len(args) < 1 || len(args) > 20 {
			return "", false
		}
		for _, a := range args {
			if kind == "items" && !counts.MatchString(a) || kind == "containers" && !member(a, "items", "armor", "weapons", "keyitems", "dropslot", "food", "all") {
				return "", false
			}
		}
		return strings.Join(args, " "), true
	case "palfilter":
		return v, palFilter.MatchString(v)
	}
	return "", false
}
func Build(j Job, user string) (string, Spec, error) {
	s, ok := Find(j.Name)
	if !ok || len(j.Args) > len(s.Fields) || j.Action != "rcon" || len(j.Data) > 0 || j.Category != "" || j.Revision != "" {
		return "", Spec{}, errors.New("命令不在白名单内或参数不符")
	}
	parts := []string{s.Command}
	if s.Target != "" {
		if !account.MatchString(user) || strings.Contains(user, "..") {
			return "", s, errors.New("请核对已匹配的账号")
		}
		parts = append(parts, user)
	} else if user != "" {
		return "", s, errors.New("此命令不能指定账号")
	}
	if j.Name == "setting.list" {
		parts = append(parts, "list")
	}
	for i, f := range s.Fields {
		val := ""
		if i < len(j.Args) {
			val = j.Args[i]
		}
		if f.Optional && val == "" {
			continue
		}
		a, yes := format(f.Kind, val)
		if !yes {
			return "", s, fmt.Errorf("请核对 %s 参数", f.Label)
		}
		parts = append(parts, a)
	}
	if j.Name == "setting.get" {
		parts = append(parts, "get")
	}
	return strings.Join(parts, " "), s, nil
}
func (j Job) ReadOnly() bool {
	switch j.Action {
	case "rcon":
		s, ok := Find(j.Name)
		return ok && s.Query
	case "status", "documents", "document", "logs", "commands":
		return true
	}
	return false
}
func (j Job) Title() string {
	if j.Action == "rcon" {
		s, _ := Find(j.Name)
		return s.Title
	}
	if j.Action == "write" {
		return "保存游戏端文件 · " + j.Name
	}
	return ""
}
