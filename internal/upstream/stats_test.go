package upstream

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestWorkerJSONRoundTrip(t *testing.T) {
	for _, raw := range []string{
		`{"pals":{"slot0":{"pal_id":"SheepBall","Level":5,"Nickname":"sample","skin_id":"Blue","worker_sick":false}}}`,
		`{"pals":[{"PalID":"SheepBall","Level":5,"Nickname":"sample","skin_id":"Blue","worker_sick":false}]}`,
	} {
		var camp Camp
		if err := json.Unmarshal([]byte(raw), &camp); err != nil || len(camp.Workers) != 1 {
			t.Fatal("unreadable camp", err)
		}
		if camp.Workers[0].Attributes["skin_id"] != "Blue" || camp.Workers[0].Attributes["worker_sick"] != "否" {
			t.Fatal("lost fields")
		}
		saved, err := json.Marshal(camp)
		if err != nil {
			t.Fatal(err)
		}
		var copy Camp
		for i := 0; i < 2; i++ {
			if err := json.Unmarshal(saved, &copy); err != nil || !reflect.DeepEqual(copy.Workers, camp.Workers) {
				t.Fatal("lost or duplicated workers", err)
			}
		}
		if err := json.Unmarshal([]byte(`{"pals":[]}`), &copy); err != nil || len(copy.Workers) != 0 {
			t.Fatal("retained old roster")
		}
	}
}

func TestStatsRedactionAndText(t *testing.T) {
	data := toFields(map[string]any{
		"已用": 4, "PalFluid": 7.0, "Clock": "14:03:50", "Separator": "::",
		"UserID": "disallowed", "PlayerUID": "disallowed", "uid": "disallowed", "actor_uuid": "disallowed", "GuildUUID": "disallowed",
	})
	want := Fields{"已用": "4", "PalFluid": "7", "Clock": "14:03:50", "Separator": "::"}
	if !reflect.DeepEqual(data, want) {
		t.Fatal("wrong statistics or unfiltered identifiers", data)
	}
	for _, s := range []string{"192.0.2.33", "2001:db8::12", "::1", "2001:db8:1:1:1:1:1:1"} {
		if Clean(s, 120) != "***" {
			t.Error("address not masked")
		}
	}
}
