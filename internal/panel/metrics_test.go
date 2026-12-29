package panel

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestMetricsAPIWindowAndExpiry(t *testing.T) {
	r := fixture(t)
	path := "/app/servers/" + r.srv.ID + "/tokens"
	var key struct{ ID, Token string }
	r.call(path, obj{"label": "metrics consumer", "days": 1, "scopes": []string{"metrics"}, "proof": proofTest}, &key, 200)
	fetch := func(scope string, status int) obj {
		req := httptest.NewRequest("GET", r.a.cfg.origin+"/v1/servers/"+r.srv.ID+"/"+scope, nil)
		req.RemoteAddr = "192.168.1.10:3245"
		req.Header.Set("Authorization", "Bearer "+key.Token)
		result := httptest.NewRecorder()
		r.a.ServeHTTP(result, req)
		if result.Code != status {
			t.Fatalf("status %d, want %d", result.Code, status)
		}
		var value obj
		if json.Unmarshal(result.Body.Bytes(), &value) != nil {
			t.Fatal("not JSON")
		}
		return value
	}
	got := fetch("metrics?minutes=9999", 200)
	if got["minutes"] != float64(1440) || got["stale"] != false || got["averageOnline"] != float64(5) || got["peakOnline"] != float64(5) {
		t.Fatal(got)
	}
	for _, field := range []string{"players", "world", "ip", "coordinates", "user", "token", "secret"} {
		if _, ok := got[field]; ok {
			t.Fatal("forbidden field", field)
		}
	}
	fetch("status", 403)
	if _, e := r.a.db.Exec("DELETE FROM samples WHERE site=?", r.srv.ID); e != nil {
		t.Fatal(e)
	}
	got = fetch("metrics?minutes=30", 200)
	if got["stale"] != true || got["samples"] != float64(0) || got["averageOnline"] != nil {
		t.Fatal(got)
	}
	if _, e := r.a.db.Exec("UPDATE tokens SET expires=1 WHERE id=?", key.ID); e != nil {
		t.Fatal(e)
	}
	fetch("metrics", 401)
}
