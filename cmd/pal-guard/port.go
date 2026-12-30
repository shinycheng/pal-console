package main

import (
	"fmt"
	"strings"
)

func containsPort(data string, p int) bool {
	want := fmt.Sprintf(":%04X", p)
	for _, row := range strings.Split(data, "\n") {
		f := strings.Fields(row)
		if len(f) > 3 && strings.HasSuffix(f[1], want) && f[3] == "07" {
			return true
		}
	}
	return false
}
