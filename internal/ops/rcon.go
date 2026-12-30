package ops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// RCON is bound to the game process's own network namespace. Never dial
// arbitrary addresses, replay a command, or return the authentication frame.
type Console struct {
	Port     int
	Password string
	Base64   bool
}

func packet(id, typ int32, data []byte) []byte {
	b := make([]byte, len(data)+14)
	binary.LittleEndian.PutUint32(b, uint32(len(data)+10))
	binary.LittleEndian.PutUint32(b[4:], uint32(id))
	binary.LittleEndian.PutUint32(b[8:], uint32(typ))
	copy(b[12:], data)
	return b
}
func response(r io.Reader) (int32, int32, []byte, error) {
	var raw [4]byte
	if _, e := io.ReadFull(r, raw[:]); e != nil {
		return 0, 0, nil, e
	}
	n := binary.LittleEndian.Uint32(raw[:])
	if n < 10 || n > 1<<20 {
		return 0, 0, nil, errors.New("invalid rcon frame")
	}
	b := make([]byte, n)
	if _, e := io.ReadFull(r, b); e != nil {
		return 0, 0, nil, e
	}
	if !bytes.HasSuffix(b, []byte{0, 0}) {
		return 0, 0, nil, errors.New("invalid rcon terminator")
	}
	return int32(binary.LittleEndian.Uint32(b)), int32(binary.LittleEndian.Uint32(b[4:])), b[8 : n-2], nil
}
func (c Console) send(ctx context.Context, command string) (string, bool, error) {
	if c.Port <= 0 || c.Port > 65535 || c.Password == "" {
		return "", false, errors.New("RCON 未配置")
	}
	conn, e := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp", fmt.Sprint("127.0.0.1:", c.Port))
	if e != nil {
		return "", false, e
	}
	defer conn.Close()
	end := time.Now().Add(6 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(end) {
		end = dl
	}
	_ = conn.SetDeadline(end)
	if _, e = conn.Write(packet(41, 3, []byte(c.Password))); e != nil {
		return "", false, e
	}
	id, t, _, e := response(conn)
	if e == nil && id == 41 && t == 0 {
		id, t, _, e = response(conn)
	}
	if e != nil || id != 41 || t != 2 {
		return "", false, errors.New("RCON 认证失败")
	}
	if c.Base64 {
		command = base64.StdEncoding.EncodeToString([]byte(command))
	}
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	if _, e = conn.Write(packet(42, 2, []byte(command))); e != nil {
		return "", true, e
	}
	id, t, b, e := response(conn)
	if e != nil || id != 42 || t != 0 {
		return "", true, errors.New("RCON 回执异常")
	}
	if len(b) >= 4000 {
		_ = conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
		for len(b) < 1<<20 {
			more, mt, p, err := response(conn)
			if err != nil || more != 42 || mt != 0 || len(p) == 0 {
				break
			}
			b = append(b, p...)
			if len(p) < 4000 {
				break
			}
		}
	}
	if c.Base64 {
		if raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b))); err == nil && utf8.Valid(raw) {
			b = raw
		}
	}
	return strings.TrimSpace(strings.ReplaceAll(string(b), c.Password, "[hidden]")), true, nil
}

var cmdName = regexp.MustCompile(`^[a-zA-Z0-9_]{2,40}$`)

func (c Console) Discover(ctx context.Context) (map[string]int, error) {
	_, available, err := c.negotiate(ctx)
	return available, err
}

// Config.json may have been saved but not yet reloaded. Only the fixed,
// read-only discovery query may be sent in the other encoding. Never retry
// a failed login or a real command.
func (c Console) negotiate(ctx context.Context) (Console, map[string]int, error) {
	for i := 0; i < 2; i++ {
		s, sent, e := c.send(ctx, "getrconcmds")
		if e != nil && (!sent || ctx.Err() != nil) {
			return c, nil, e
		}
		if e == nil {
			if available := parseCommands(s); len(available) > 0 {
				return c, available, nil
			}
		}
		c.Base64 = !c.Base64
	}
	return c, nil, errors.New("缺少插件命令清单")
}

func parseCommands(s string) map[string]int {
	cap := map[string]int{}
	for _, chunk := range strings.Split(s, ";") {
		key, num, _ := strings.Cut(strings.TrimSpace(chunk), ":")
		n, e := strconv.Atoi(num)
		if cmdName.MatchString(key) && n >= 0 && e == nil {
			cap[key] = n
		}
	}
	return cap
}

var highriskText = regexp.MustCompile(`(?i)(?:adminpassword|serverpassword|password\s*[:=]|apikey|secret|token\s*[:=]|authorization|bearer\s|discord(?:app)?\.com/api/webhooks/|adminlogin|/adminpassword|[a-zA-Z0-9_-]{48,})`)
var personal = regexp.MustCompile(`(?i)\b(?:(?:steam|epic|xbox|gdk|psn|unknown)_[a-z0-9_.:-]+|[0-9a-f]{32}|\d{15,20}|(?:\d{1,3}\.){3}\d{1,3}|(?:[a-f0-9]{1,4}:){2,7}[a-f0-9]{0,4})\b`)
var failedText = regexp.MustCompile(`(?i)^(?:\[(?:error|failed|failure)\]|error|failed|failure|unknown command|invalid |(?:player|command) not found|not allowed|no permission|permission denied|usage:|access denied)`)

var successText = regexp.MustCompile(`(?i)^(?:\[success\]|success(?:fully)?\b|ok\b|done\b|已成功|成功|\{"success"\s*:\s*true)`)

func Mask(s string) string {
	if highriskText.MatchString(s) {
		return "[已隐藏含敏感字段的记录]"
	}
	return personal.ReplaceAllString(s, "***")
}
func safeResult(s string, permitIP bool) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) > 90000 {
		s = s[:90000] + "\n…（内容过长，已截断）"
	}
	lines := strings.Split(s, "\n")
	for n, v := range lines {
		if !permitIP || highriskText.MatchString(v) {
			lines[n] = Mask(v)
		}
	}
	return strings.Join(lines, "\n")
}
func CommandsAvailable(cap map[string]int) []Spec {
	out := []Spec{}
	for _, s := range Commands {
		if _, ok := cap[s.Command]; ok {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Query && !out[j].Query })
	return out
}
func (c Console) Run(ctx context.Context, j Job, user string) Reply {
	cmd, s, e := Build(j, user)
	if e != nil {
		return Refuse(e.Error())
	}
	active, cap, err := c.negotiate(ctx)
	if err != nil {
		return Refuse("无法读取 RCON 命令列表，请检查游戏端口和权限")
	}
	if _, ok := cap[s.Command]; !ok {
		return Refuse("本版插件未提供该命令")
	}
	output, sent, e := active.send(ctx, cmd)
	if e != nil && !sent {
		return Refuse("RCON 连接或凭据不可用，未发送")
	}
	if e != nil || output == "" {
		return Unknown("命令已发出但无清晰回执，请先核对")
	}
	if failedText.MatchString(output) {
		return Refuse("游戏拒绝操作，请检查目标及参数")
	}
	if s.Query {
		return OK(map[string]any{"output": safeResult(output, s.Key == "getip")})
	}
	brief := []rune(Mask(strings.ReplaceAll(output, "\n", " ")))
	if len(brief) > 135 {
		brief = brief[:135]
	}
	if !successText.MatchString(output) {
		return Unknown("已收到 RCON 回复，请在游戏中核实 · " + string(brief))
	}
	return Reply{Result: "ok", Note: "RCON 已确认 · " + string(brief)}
}
