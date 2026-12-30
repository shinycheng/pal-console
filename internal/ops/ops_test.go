package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
