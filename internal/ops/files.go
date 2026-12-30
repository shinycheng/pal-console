package ops

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
)

const fileLimit = 96 << 10
const masked = "__PAL_KEEP_PRIVATE__"

var areas = map[string]string{"config": ".", "templates": "Pals/Templates", "summons": "Pals/Summons", "rules": "Pals/ImportRules"}
var logs = map[string]string{"main": "Logs", "rest": "Logs/RESTAPI", "cheats": "Logs/Cheats", "network": "Logs/Network", "damage": "Logs/Damage", "summonDamage": "Logs/SummonDamage"}

type Resource struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	Revision string `json:"revision,omitempty"`
	Changed  int64  `json:"changed,omitempty"`
	Bytes    int64  `json:"bytes,omitempty"`
	Data     any    `json:"data,omitempty"`
}

func safeName(cat, name string) bool {
	if cat == "config" {
		return name == "Config.json" || name == "WhiteList.json"
	}
	_, ok := areas[cat]
	return ok && fileRE.MatchString(name)
}
func filePath(cat, name string) string { return path.Join(areas[cat], name) }
func (j Job) ValidFile() bool {
	return safeName(j.Category, j.Name) && len(j.Args) == 0 &&
		(j.Action == "document" || j.Action == "write" && len(j.Data) > 0 && len(j.Data) <= fileLimit && json.Valid(j.Data) && (j.Revision == "new" || len(j.Revision) == 64))
}
func fileRev(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func realDirectory(root *os.Root, folder string) bool {
	for p := folder; p != "."; p = path.Dir(p) {
		st, e := root.Lstat(p)
		if e != nil || !st.IsDir() {
			return false
		}
	}
	return true
}
func readConf(root *os.Root, fn string) ([]byte, error) {
	if !realDirectory(root, path.Dir(fn)) {
		return nil, errors.New("invalid parent")
	}
	st, e := root.Lstat(fn)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() > fileLimit {
		return nil, errors.New("unexpected file")
	}
	f, e := root.Open(fn)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, fileLimit+1))
	if e != nil || len(raw) > fileLimit {
		return nil, errors.New("oversized")
	}
	return raw, nil
}
func withoutBOM(raw []byte) []byte { return bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}) }
func hide(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for k, t := range v {
			l := strings.ToLower(k)
			if _, isBool := t.(bool); isBool {
				continue
			}
			if strings.Contains(l, "password") || strings.Contains(l, "secret") || strings.Contains(l, "token") || strings.HasPrefix(l, "webhookurl_") {
				if t != "" {
					v[k] = masked
				}
			} else {
				v[k] = hide(t)
			}
		}
	case []any:
		for i := range v {
			v[i] = hide(v[i])
		}
	}
	return value
}
func fileInventory(root *os.Root, group map[string]string, isLog bool) []Resource {
	result := []Resource{}
	for cat, dir := range group {
		if !realDirectory(root, dir) {
			continue
		}
		entries, e := fs.ReadDir(root.FS(), dir)
		if e != nil {
			continue
		}
		for _, ent := range entries {
			n := ent.Name()
			if isLog && !safeLog.MatchString(n) || !isLog && !safeName(cat, n) {
				continue
			}
			fi, e := ent.Info()
			if e != nil || !fi.Mode().IsRegular() {
				continue
			}
			result = append(result, Resource{Category: cat, Name: n, Changed: fi.ModTime().Unix(), Bytes: fi.Size()})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Changed != result[j].Changed {
			return result[i].Changed > result[j].Changed
		}
		return result[i].Name < result[j].Name
	})
	return result[:min(400, len(result))]
}
func readDocument(root *os.Root, j Job) Reply {
	if !j.ValidFile() {
		return Refuse("不支持的配置文档")
	}
	b, e := readConf(root, filePath(j.Category, j.Name))
	var data any
	if e != nil || json.Unmarshal(withoutBOM(b), &data) != nil {
		return Refuse("文件不可用或不是有效的 JSON")
	}
	return OK(Resource{Category: j.Category, Name: j.Name, Revision: fileRev(b), Data: hide(data)})
}

var webhookRE = regexp.MustCompile(`^https://(?:discord|discordapp)\.com/api/webhooks/[0-9]+/[\w.-]+$`)

func validConfig(dst, orig map[string]any) error {
	if len(orig) == 0 || len(dst) != len(orig) || dst["version"] != orig["version"] {
		return errors.New("需要保留当前版本和全部原有配置字段")
	}
	for k, v := range dst {
		was, ok := orig[k]
		if !ok || v == nil {
			return errors.New("存在未知或空字段")
		}
		if v == masked {
			dst[k] = was
			continue
		}
		if reflect.TypeOf(was) != reflect.TypeOf(v) {
			return fmt.Errorf("字段类型不符：%s", k)
		}
		if reflect.DeepEqual(v, was) {
			continue
		}
		switch val := v.(type) {
		case map[string]any:
			before := was.(map[string]any)
			if k != "PalWebhooks" || len(val) != len(before) {
				return errors.New("不支持修改这个嵌套配置")
			}
			for name, t := range val {
				prior, known := before[name]
				s, ok := t.(string)
				if !ok || !known {
					return errors.New("未知的消息推送渠道")
				}
				if s == masked {
					val[name] = prior
					continue
				}
				if s != "" && !webhookRE.MatchString(s) {
					return errors.New("推送仅接受 Discord 的 HTTPS Webhook 地址")
				}
			}
		case []any:
			if len(val) > 1024 {
				return errors.New("列表过长")
			}
			for _, a := range val {
				s, yes := a.(string)
				if !yes || len(s) > 1024 || strings.ContainsRune(s, 0) {
					return errors.New("列表项格式无效")
				}
				if k == "adminIPs" && !member(s, "127.0.0.1", "::1") && !PublicAdmin(s) {
					existing := false
					for _, b := range was.([]any) {
						if s == b {
							existing = true
						}
					}
					if !existing {
						return errors.New("管理授权不能添加通配符或共享的网桥地址")
					}
				}
			}
		case string:
			if len(val) > 4096 || strings.ContainsRune(val, 0) {
				return errors.New("配置文本过长或不合法")
			}
		case float64:
			if val < -1000000 || val > 1e9 {
				return errors.New("数值超出范围")
			}
		}
	}
	if ips, ok := dst["adminIPs"].([]any); ok && dst["adminAutoLogin"] == true && len(ips) == 0 {
		return errors.New("启用管理员自动登录时必须限制来源地址")
	}
	if dst["adminAutoLogin"] == true && dst["useAdminWhitelist"] != true {
		return errors.New("管理员自动登录须限制来源")
	}
	return nil
}
func validateDoc(j Job, raw []byte) ([]byte, error) {
	var before, after any
	if len(raw) > 0 && json.Unmarshal(withoutBOM(raw), &before) != nil {
		return nil, errors.New("原始文件无法解析，拒绝覆盖")
	}
	if !j.ValidFile() || json.Unmarshal(j.Data, &after) != nil {
		return nil, errors.New("JSON 无效或文件过大")
	}
	if j.Category == "config" && j.Name == "WhiteList.json" {
		list, ok := after.([]any)
		if !ok {
			return nil, errors.New("白名单必须是 JSON 数组")
		}
		for _, n := range list {
			v, ok := n.(string)
			if !ok || (!account.MatchString(v) && !Addr(v)) {
				return nil, errors.New("需要有效的账号 ID 或独立 IPv4")
			}
		}
	} else {
		fields, ok := after.(map[string]any)
		if !ok || len(fields) == 0 {
			return nil, errors.New("请填写 JSON 对象")
		}
		switch j.Category {
		case "config":
			prev, _ := before.(map[string]any)
			if err := validConfig(fields, prev); err != nil {
				return nil, err
			}
		case "templates":
			kind, _ := fields["PalID"].(string)
			level, _ := fields["Level"].(float64)
			if !symbol.MatchString(kind) || level < 1 || level > 65 || level != float64(int(level)) {
				return nil, errors.New("模板需要有效的 PalID 和 1 至 65 级")
			}
		case "summons":
			nm, _ := fields["PalTemplate"].(string)
			if !fileRE.MatchString(nm) && !symbol.MatchString(nm) {
				return nil, errors.New("召唤活动请填写已安装的帕鲁模板文件名")
			}
		}
	}
	data, e := json.MarshalIndent(after, "", "  ")
	if len(data) >= fileLimit {
		return nil, errors.New("格式化后文件过大")
	}
	return append(data, '\n'), e
}
func writeDocument(root *os.Root, j Job, dry bool) Reply {
	if !j.ValidFile() || j.Action != "write" {
		return Refuse("文件名、大小或版本无效")
	}
	fn := filePath(j.Category, j.Name)
	b, e := readConf(root, fn)
	if j.Revision == "new" {
		if j.Category == "config" || !errors.Is(e, fs.ErrNotExist) {
			return Refuse("仅能创建新的游戏模板、召唤或导入规则文件")
		}
	} else if e != nil || j.Revision != fileRev(b) {
		return Refuse("游戏端文件已变化，请重新读取再编辑")
	}
	data, e := validateDoc(j, b)
	if e != nil {
		return Refuse(e.Error())
	}
	if j.Category == "config" {
		var cfg map[string]any
		var wl []any
		source, err := readConf(root, "Config.json")
		if err != nil {
			return Refuse("无法读取插件设置")
		}
		wlSource, err := readConf(root, "WhiteList.json")
		if err != nil {
			return Refuse("无法读取入服名单")
		}
		if j.Name == "Config.json" {
			source = data
		} else {
			wlSource = data
		}
		if json.Unmarshal(withoutBOM(source), &cfg) != nil || json.Unmarshal(withoutBOM(wlSource), &wl) != nil {
			return Refuse("请检查现有配置和入服名单格式")
		}
		if cfg["useWhitelist"] == true && len(wl) == 0 {
			return Refuse("请先添加玩家，再开启入服白名单")
		}
	}
	if dry {
		return OK(true)
	}
	var rnd [12]byte
	rand.Read(rnd[:])
	tmp := path.Join(areas[j.Category], fmt.Sprintf(".edit-%x.tmp", rnd[:]))
	f, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return Refuse("无法写入插件目录")
	}
	defer root.Remove(tmp)
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		return Refuse("保存未完成，原文件已保留")
	}
	if j.Revision == "new" {
		if e = root.Link(tmp, fn); e != nil {
			return Refuse("创建失败，文件可能已存在")
		}
	} else {
		current, err := readConf(root, fn)
		if err != nil || fileRev(current) != j.Revision {
			return Refuse("检测到并发修改，未覆盖")
		}
		if e = root.Rename(tmp, fn); e != nil {
			return Refuse("无法替换文件，原文件已保留")
		}
	}
	dir, e := root.Open(path.Dir(fn))
	if e == nil {
		e = dir.Sync()
		dir.Close()
	}
	if e != nil {
		return Unknown("已替换文件，持久化状态待核实")
	}
	return Reply{Result: "ok", Note: "文件已保存。配置和名单需单独重载生效。"}
}

var safeLog = regexp.MustCompile(`^[\w. -]{1,112}\.log$`)

func logTail(root *os.Root, j Job) Reply {
	records := fileInventory(root, logs, true)
	cat := j.Category
	name := j.Name
	if name == "" {
		for _, p := range records {
			if cat == "" || cat == p.Category {
				cat = p.Category
				name = p.Name
				break
			}
		}
	}
	if name == "" {
		return OK(map[string]any{"files": records, "lines": []string{}})
	}
	dir, ok := logs[cat]
	if !ok || !safeLog.MatchString(name) || !realDirectory(root, dir) {
		return Refuse("不支持的日志")
	}
	fn := path.Join(dir, name)
	st, e := root.Lstat(fn)
	if e != nil || !st.Mode().IsRegular() {
		return Refuse("日志无法读取")
	}
	f, e := root.Open(fn)
	if e != nil {
		return Refuse("无法打开日志")
	}
	defer f.Close()
	pos := max(int64(0), st.Size()-65536)
	if _, e = f.Seek(pos, 0); e != nil {
		return Refuse("日志无法定位")
	}
	b, e := io.ReadAll(io.LimitReader(f, 65536))
	if e != nil {
		return Refuse("读取失败")
	}
	lines := strings.Split(strings.ToValidUTF8(string(b), ""), "\n")
	if pos > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	out := []string{}
	for _, v := range lines[max(0, len(lines)-240):] {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if strings.Contains(strings.ToLower(v), "[chat]") || strings.Contains(strings.ToLower(v), "[chat:") {
			v = "[已隐藏聊天内容]"
		}
		r := []rune(Mask(v))
		out = append(out, string(r[:min(480, len(r))]))
	}
	return OK(map[string]any{"files": records, "name": name, "category": cat, "lines": out, "at": time.Now().Unix()})
}
func Files(dir string, j Job, dry bool) Reply {
	root, e := os.OpenRoot(dir)
	if e != nil {
		return Refuse("插件目录不可用")
	}
	defer root.Close()
	switch j.Action {
	case "documents":
		return OK(fileInventory(root, areas, false))
	case "document":
		return readDocument(root, j)
	case "write":
		return writeDocument(root, j, dry)
	case "logs":
		return logTail(root, j)
	}
	return Refuse("不支持的文件操作")
}
