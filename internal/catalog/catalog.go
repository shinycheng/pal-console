// Package catalog holds the versioned local allowlist. IDs are case sensitive.
package catalog

import (
	_ "embed"
	"encoding/json"
	"strings"
)

const Version = "1.1.1-pst.f45a48e.1"

//go:embed data.json
var file []byte

type Entry struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Alias    string `json:"alias"`
}

var entries []Entry
var byID = map[string]Entry{}

func init() {
	if err := json.Unmarshal(file, &entries); err != nil {
		panic(err)
	}
	for _, e := range entries {
		byID[e.Type+"/"+e.ID] = e
	}
}
func Find(kind, id string) (Entry, bool) { e, ok := byID[kind+"/"+id]; return e, ok }
func Search(kind, query, category string) []Entry {
	out := []Entry{}
	q := strings.ToLower(strings.TrimSpace(query))
	for _, e := range entries {
		if kind != "" && kind != e.Type || category != "" && category != e.Category {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(e.Name+" "+e.ID+" "+e.Alias), q) {
			out = append(out, e)
		}
	}
	return out
}
