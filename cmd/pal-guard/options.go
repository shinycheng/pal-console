package main

import (
	"errors"
	"strconv"
	"strings"
)

// Unreal quotes the two passwords. Accept literal text plus escaped quotes
// and backslashes. Invalid quoting must fail before a private server starts.
func iniString(value string) (string, bool) {
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return "", false
	}
	var out strings.Builder
	for i := 1; i < len(value)-1; i++ {
		c := value[i]
		if c == '"' || c < 32 {
			return "", false
		}
		if c == '\\' {
			i++
			if i >= len(value)-1 || (value[i] != '"' && value[i] != '\\') {
				return "", false
			}
			c = value[i]
		}
		out.WriteByte(c)
	}
	return out.String(), true
}

// Only accept top-level keys from the active OptionSettings tuple. Values in
// comments, nested tuples or quoted server descriptions never count as keys.
func gameOptions(raw []byte) (map[string]string, error) {
	invalid := errors.New("invalid or ambiguous PalWorldSettings.ini")
	active := false
	var tuple string
	for _, line := range strings.Split(strings.TrimPrefix(string(raw), "\uFEFF"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			active = strings.EqualFold(line, "[/Script/Pal.PalGameWorldSettings]")
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !active || !found || !strings.EqualFold(strings.TrimSpace(key), "OptionSettings") {
			continue
		}
		value = strings.TrimSpace(value)
		if tuple != "" || !strings.HasPrefix(value, "(") {
			return nil, invalid
		}
		tuple = value
	}
	if tuple == "" {
		return nil, invalid
	}
	opts := map[string]string{}
	start, depth := 1, 1
	quoted, escape := false, false
	for i := 1; i < len(tuple); i++ {
		c := tuple[i]
		if quoted {
			if escape {
				escape = false
			} else if c == '\\' {
				escape = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
			continue
		case '(':
			depth++
			continue
		case ')':
			depth--
			if depth > 0 {
				continue
			}
		case ',':
			if depth != 1 {
				continue
			}
		default:
			continue
		}
		k, v, found := strings.Cut(tuple[start:i], "=")
		k = strings.ToLower(strings.TrimSpace(k))
		switch k {
		case "adminpassword", "serverpassword", "restapienabled", "restapiport", "rconenabled", "rconport":
			if _, exists := opts[k]; exists || !found {
				return nil, invalid
			}
			v = strings.TrimSpace(v)
			if k == "adminpassword" || k == "serverpassword" {
				var valid bool
				if v, valid = iniString(v); !valid {
					return nil, invalid
				}

			}
			opts[k] = v
		}
		if depth == 0 {
			tail := strings.TrimSpace(tuple[i+1:])
			if tail != "" && !strings.HasPrefix(tail, ";") && !strings.HasPrefix(tail, "#") && !strings.HasPrefix(tail, "//") {
				return nil, invalid
			}
			return opts, nil
		}
		start = i + 1
	}
	return nil, invalid
}

func localPort(opts map[string]string, key string, def int) (int, error) {
	value, ok := opts[key]
	if !ok {
		return def, nil
	}
	n, err := strconv.ParseUint(value, 10, 16)
	if err != nil || n == 0 || len(value) > 5 {
		return 0, errors.New("invalid local port")
	}
	return int(n), nil
}

func gameSettings(raw []byte, requirePassword bool) (admin string, rest, rcon int, err error) {
	opts, err := gameOptions(raw)
	if err != nil {
		return "", 0, 0, err
	}
	admin = opts["adminpassword"]
	if strings.TrimSpace(admin) == "" || !strings.EqualFold(opts["restapienabled"], "true") {
		return "", 0, 0, errors.New("need game REST and one admin password")
	}
	if requirePassword && strings.TrimSpace(opts["serverpassword"]) == "" {
		return "", 0, 0, errors.New("expected existing private join password")
	}
	rest, err = localPort(opts, "restapiport", 8212)
	if err != nil {
		return "", 0, 0, err
	}
	if strings.EqualFold(opts["rconenabled"], "true") {
		rcon, err = localPort(opts, "rconport", 25575)
		if err != nil {
			return "", 0, 0, err
		}
	}
	return admin, rest, rcon, nil
}
