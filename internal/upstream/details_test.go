package upstream

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestInventoryEmptyMissingAndUnknown(t *testing.T) {
	const acct = "steam_76561198000001234"
	const uid = "bc7f25d8142e4c1fab0f9011a20114df"
	for _, test := range []struct {
		name, inventory string
		code            Code
		size            int
	}{
		{"confirmed_empty", `{"Items":{"Available":true,"UsedSlots":0,"Slots":{}}}`, OK, 0},
		{"new_id", `{"Items":{"Available":true,"UsedSlots":1,"Slots":{"0":{"ItemID":"NewUnmappedResource","Count":1}}}}`, OK, 1},
		{"missing_slots", `{"Items":{"Available":true,"UsedSlots":0}}`, Changed, 0},
		{"partial_slots", `{"Items":{"Available":true,"UsedSlots":1,"Slots":{}}}`, Changed, 0},
		{"unavailable", `{"Items":{"Available":false}}`, Changed, 0},
		{"unknown_owner", `{}`, Changed, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := `{"Meta":{"PlayerUID":"` + uid + `"},"Inventory":` + test.inventory + `}`
			cfg := Config{Plugin: "https://fixture.invalid/v1/pdapi", Keys: Credentials{Read: "training-only"}}
			c := New(cfg, transport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/v1/pdapi/items/"+acct || r.Method != "GET" {
					t.Fatal("unexpected route")
				}
				return &http.Response{Request: r, StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(payload))}, nil
			}))
			d, status := c.Detail(context.Background(), "items", acct, uid)
			if status != test.code || len(d.Rows) != test.size {
				t.Fatal(status, d)
			}
			if test.name == "new_id" && (d.Rows[0].ID != "NewUnmappedResource" || d.Rows[0].Name != "未收录") {
				t.Fatal("unmapped ID was lost")
			}
			_, status = c.Detail(context.Background(), "items", acct, "ba7330a1499b4440a8da349d4a934936")
			if status != Changed {
				t.Fatal("cross-character snapshot accepted")
			}
		})
	}
}
