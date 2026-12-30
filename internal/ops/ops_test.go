package ops

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRejectMalformed(t *testing.T) {
	good := Job{Action: "rcon", Name: "settime", Args: []string{"21"}}
	cmd, _, e := Build(good, "")
	if cmd != "settime 21" || e != nil {
		t.Fatal(e)
	}
	for _, n := range []string{"-2", "24", "0;save", "day\nquit", "day ", "0&&echo"} {
		good.Args[0] = n
		if _, _, e = Build(good, ""); e == nil {
			t.Fatal(n)
		}
	}
	for _, q := range []Job{{Action: "rcon", Name: "tp", Args: []string{"NaN", "0", "0"}}, {Action: "rcon", Name: "save"}, {Action: "rcon", Name: "shutdown"}, {Action: "rcon", Name: "getpos", Args: []string{"dangerous"}}, {Action: "rcon", Name: "summon", Args: []string{"../secret.json"}}} {
		if _, _, e := Build(q, ""); e == nil {
			t.Fatal(q)
		}
	}
	q := Job{Action: "rcon", Name: "deletepals", Args: []string{"ID Anubis Level>10 Gender male", "2"}}
	if cmd, _, e = Build(q, "steam_training"); e != nil || !strings.HasSuffix(cmd, "Limit 2") {
		t.Fatal(e)
	}
	q.Args[0] = "all"
	if _, _, e := Build(q, "steam_training"); e == nil {
		t.Fatal()
	}
}
func TestFilesGuard(t *testing.T) {
	p := t.TempDir()
	f := filepath.Join(p, "Config.json")
	os.WriteFile(f, []byte(`{"version":"1","logChat":false,"useWhitelist":false,"PalWebhooks":{"webhookURL_Test":"private"}}`), 0600)
	os.WriteFile(filepath.Join(p, "WhiteList.json"), []byte("[]"), 0600)
	r := Files(p, Job{Action: "document", Category: "config", Name: "Config.json"}, false)
	if r.Result != "ok" || strings.Contains(string(r.Body), "private") {
		t.Fatal(r.Note)
	}
	var doc Resource
	json.Unmarshal(r.Body, &doc)
	raw, _ := json.Marshal(doc.Data)
	j := Job{Action: "write", Category: "config", Name: "Config.json", Data: json.RawMessage(strings.Replace(string(raw), `"logChat":false`, `"logChat":true`, 1)), Revision: doc.Revision}
	if v := Files(p, j, false); v.Result != "ok" {
		t.Fatal(v)
	}
	b, _ := os.ReadFile(f)
	if !strings.Contains(string(b), "private") || !strings.Contains(string(b), `"logChat": true`) {
		t.Fatal()
	}
	if Files(p, j, false).Result != "rejected" {
		t.Fatal("stale write")
	}
	j.Revision = fileRev(b)
	j.Data = []byte(strings.Replace(string(b), `"useWhitelist": false`, `"useWhitelist": true`, 1))
	if Files(p, j, false).Result != "rejected" {
		t.Fatal("empty whitelist")
	}
	if Files(p, Job{Action: "document", Category: "templates", Name: "../Config.json"}, false).Result != "rejected" {
		t.Fatal()
	}
	os.MkdirAll(filepath.Join(p, "Pals/Templates"), 0700)
	os.Symlink(f, filepath.Join(p, "Pals/Templates/Link.json"))
	if Files(p, Job{Action: "document", Category: "templates", Name: "Link.json"}, false).Result != "rejected" {
		t.Fatal()
	}
	if Files(p, Job{Action: "write", Category: "templates", Name: "test.json", Data: []byte(`{"PalID":"SheepBall","Level":5}`), Revision: "new"}, false).Result != "ok" {
		t.Fatal()
	}
}

func TestRedactionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ kind, name, content string }{
		{"config", "Config.json", `{"version":"1","logChat":false,"empty":null,"nested":[{"accessToken":"keep-me"}],"PalWebhooks":{"other":"also-keep","unset":null}}`},
		{"templates", "Pal.json", `{"PalID":"Anubis","Level":3,"nested":{"secret":"keep-me","keys":[{"apiKey":"also-keep"}]}}`},
		{"rules", "Rule.json", `{"enabled":true,"nested":{"password":"keep-me","keys":[{"httpToken":"also-keep"}]}}`},
		{"summons", "Summon.json", `{"PalTemplate":"Pal.json","nested":{"secret":"keep-me","backupToken":"also-keep"}}`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			filename := filepath.Join(dir, filePath(tc.kind, tc.name))
			if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filename, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			job := Job{Action: "document", Category: tc.kind, Name: tc.name}
			read := Files(dir, job, false)
			var doc Resource
			if read.Result != "ok" || json.Unmarshal(read.Body, &doc) != nil ||
				strings.Contains(string(read.Body), "keep-me") || strings.Contains(string(read.Body), "also-keep") || strings.Count(string(read.Body), masked) != 2 {
				t.Fatal("missing redaction")
			}
			job.Action, job.Revision = "write", doc.Revision
			job.Data, _ = json.Marshal(doc.Data)
			if got := Files(dir, job, false); got.Result != "ok" {
				t.Fatal(got.Note)
			}
			var want, actual any
			b, err := os.ReadFile(filename)
			if err != nil || json.Unmarshal(b, &actual) != nil || json.Unmarshal([]byte(tc.content), &want) != nil ||
				!reflect.DeepEqual(want, actual) || strings.Contains(string(b), masked) {
				t.Fatal("round trip changed a private field")
			}
			job.Revision = fileRev(b)
			job.Data = []byte(`{"PalID":"Anubis","Level":3,"other":"__PAL_KEEP_PRIVATE__"}`)
			if Files(dir, job, false).Result != "rejected" {
				t.Fatal("unmatched placeholder was accepted")
			}
		})
	}
}

func TestAutoLoginRechecksEveryAddress(t *testing.T) {
	for _, tc := range []struct {
		ips   string
		valid bool
	}{
		{`["127.0.0.1","::1"]`, true}, {`["203.0.113.7"]`, true},
		{"[]", false}, {"null", false}, {"", false}, {`["*"]`, false},
		{`["127.0.0.1","172.25.0.1"]`, false}, {`["192.168.0.1"]`, false}, {`["100.64.0.1"]`, false},
		{`["0.0.0.0"]`, false}, {`["10.1.1.1"]`, false}, {`["127.0.0.1",null]`, false},
	} {
		raw := `{"version":"1","useAdminWhitelist":true,"adminAutoLogin":false`
		if tc.ips != "" {
			raw += `,"adminIPs":` + tc.ips
		}
		raw += "}"
		update := strings.Replace(raw, "false", "true", 1)
		j := Job{Action: "write", Category: "config", Name: "Config.json", Data: []byte(update), Revision: fileRev([]byte(raw))}
		_, err := validateDoc(j, []byte(raw))
		if (err == nil) != tc.valid {
			t.Error(tc.ips, err)
		}
	}
}

func TestFirstDocumentAndMissingWhitelist(t *testing.T) {
	dir := t.TempDir()
	config := []byte(`{"version":"1","useWhitelist":false,"logChat":false}`)
	if err := os.WriteFile(filepath.Join(dir, "Config.json"), config, 0600); err != nil {
		t.Fatal(err)
	}
	j := Job{Action: "write", Category: "config", Name: "Config.json", Revision: fileRev(config), Data: []byte(`{"version":"1","useWhitelist":false,"logChat":true}`)}
	if v := Files(dir, j, false); v.Result != "ok" {
		t.Fatal(v.Note)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "Config.json"))
	j.Revision = fileRev(data)
	j.Data = []byte(`{"version":"1","useWhitelist":true,"logChat":true}`)
	if Files(dir, j, false).Result != "rejected" {
		t.Fatal("enabled without a whitelist")
	}
	list := Job{Action: "document", Category: "config", Name: "WhiteList.json"}
	var doc Resource
	if r := Files(dir, list, false); r.Result != "ok" || json.Unmarshal(r.Body, &doc) != nil || doc.Revision != "new" {
		t.Fatal(r.Note)
	}
	list.Action, list.Data, list.Revision = "write", []byte(`["steam_training"]`), "new"
	if r := Files(dir, list, false); r.Result != "ok" {
		t.Fatal(r.Note)
	}
	if r := Files(dir, j, false); r.Result != "ok" {
		t.Fatal(r.Note)
	}
	pal := Job{Action: "write", Category: "templates", Name: "First.json", Revision: "new", Data: []byte(`{"PalID":"Anubis","Level":3}`)}
	if r := Files(dir, pal, true); r.Result != "ok" {
		t.Fatal(r.Note)
	}
	if _, err := os.Lstat(filepath.Join(dir, "Pals")); !os.IsNotExist(err) {
		t.Fatal("preview had side effects")
	}
	if r := Files(dir, pal, false); r.Result != "ok" {
		t.Fatal(r.Note)
	}
	if r := Files(dir, pal, false); r.Result != "rejected" {
		t.Fatal("overwrote existing template")
	}
	missing := t.TempDir()
	if err := os.Symlink(dir, filepath.Join(missing, "Pals")); err != nil {
		t.Fatal(err)
	}
	if r := Files(missing, pal, false); r.Result != "rejected" {
		t.Fatal("accepted symlink directory")
	}
}

func TestRareFilesRemainVisible(t *testing.T) {
	dir := t.TempDir()
	for _, folder := range []string{"Logs/RESTAPI", "Pals/Templates"} {
		if err := os.MkdirAll(filepath.Join(dir, folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"Config.json", "Logs/main.log"} {
		file := filepath.Join(dir, n)
		if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		then := time.Unix(100, 0)
		if err := os.Chtimes(file, then, then); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 405; i++ {
		for _, n := range []string{"Logs/RESTAPI/%d.log", "Pals/Templates/%d.json"} {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf(n, i)), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, action := range []string{"documents", "logs"} {
		r := Files(dir, Job{Action: action, Category: "main"}, false)
		if r.Result != "ok" || !(strings.Contains(string(r.Body), "main.log") || strings.Contains(string(r.Body), "Config.json")) {
			t.Error(action, r.Note)
		}
	}
}

func TestRCONSettingsBoundary(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "Config.json")
	if err := os.WriteFile(f, []byte("\ufeff"+`{"RCONbase64":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if mode, err := RCONEncoding(dir); err != nil || !mode {
		t.Fatal(mode, err)
	}
	if err := os.Rename(f, f+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Config.json.old", f); err != nil {
		t.Fatal(err)
	}
	if _, err := RCONEncoding(dir); err == nil {
		t.Fatal("accepted symlink configuration")
	}
}

func TestRCONNegotiatesOnlyOnRead(t *testing.T) {
	for _, encoded := range []bool{true, false} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		var probes, writes atomic.Int32
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				conn.SetDeadline(time.Now().Add(2 * time.Second))
				_, _, _, err = response(conn)
				if err != nil {
					conn.Close()
					return
				}
				conn.Write(packet(41, 2, nil))
				_, _, raw, err := response(conn)
				if err != nil {
					conn.Close()
					return
				}
				cmd := string(raw)
				if encoded {
					decoded, _ := base64.StdEncoding.DecodeString(cmd)
					cmd = string(decoded)
				}
				if cmd == "settime day" {
					writes.Add(1)
					// No receipt. A write must not be retried in either encoding.
					conn.Close()
					continue
				}
				probes.Add(1)
				reply := "unknown command"
				if cmd == "getrconcmds" {
					reply = "getrconcmds:0;settime:1"
				}
				if encoded {
					reply = base64.StdEncoding.EncodeToString([]byte(reply))
				}
				conn.Write(packet(42, 0, []byte(reply)))
				conn.Close()
			}
		}()
		c := Console{Port: ln.Addr().(*net.TCPAddr).Port, Password: "local-test-only", Base64: !encoded}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		out := c.Run(ctx, Job{Action: "rcon", Name: "settime", Args: []string{"day"}}, "")
		cancel()
		ln.Close()
		<-done
		if out.Result != "unknown" || probes.Load() != 2 || writes.Load() != 1 {
			t.Fatal(encoded, out.Note, probes.Load(), writes.Load())
		}
	}
}
