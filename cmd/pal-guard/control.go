package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"palconsole/internal/ops"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

func (g *supervisor) runLocal(ctx context.Context, c ops.Call) ops.Reply {
	if c.World != g.x.world {
		return ops.Refuse("当前站点与守护程序管理的世界不一致")
	}
	j := c.Job
	switch j.Action {
	case "status":
		return ops.OK(g.snapshot())
	case "logs", "documents", "document":
		return ops.Files(pluginDir, j, false)
	}
	if g.snapshot().State != ready || g.x.probe(ctx).State != ready {
		return ops.Refuse("游戏世界暂未就绪，已阻止操作")
	}
	if j.Action == "check-write" {
		j.Action = "write"
		return ops.Files(pluginDir, j, true)
	}
	if j.Action == "write" {
		return ops.Files(pluginDir, j, false)
	}
	if j.Action != "commands" && j.Action != "rcon" {
		return ops.Refuse("未开放此操作")
	}
	rc := ops.Console{Port: g.x.rconPort, Password: g.x.admin}
	var cfg struct{ RCONbase64 bool }
	b, err := os.ReadFile(pluginDir + "/Config.json")
	if err != nil || json.Unmarshal(b, &cfg) != nil {
		return ops.Refuse("请检查插件配置格式")
	}
	rc.Base64 = cfg.RCONbase64
	if j.Action == "commands" {
		allowed, err := rc.Discover(ctx)
		if err != nil {
			return ops.Refuse("未能读取插件的 RCON 功能，请核对配置")
		}
		return ops.OK(map[string]any{"commands": ops.CommandsAvailable(allowed), "supported": allowed})
	}
	return rc.Run(ctx, j, c.Account)
}

// Filesystem socket only. The game container creates the socket; only
// designated local panel containers receive a read-only mount of its directory.
func (g *supervisor) control() (func(), error) {
	socket := os.Getenv("PAL_GUARD_SOCKET")
	if socket == "" {
		return func() {}, nil
	}
	if !filepath.IsAbs(socket) || filepath.Base(socket) != "guard.sock" {
		return nil, errors.New("invalid guard socket")
	}
	if st, e := os.Lstat(socket); e == nil {
		if st.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("guard path already exists")
		}
		conn, err := net.DialTimeout("unix", socket, time.Second)
		if err == nil {
			conn.Close()
			return nil, errors.New("guard socket already in use")
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, errors.New("guard socket is busy or inaccessible")
		}
		if err := os.Remove(socket); err != nil {
			return nil, err
		}
	}
	l, e := net.Listen("unix", socket)
	if e != nil {
		return nil, e
	}
	if e = os.Chmod(socket, 0660); e != nil {
		l.Close()
		return nil, e
	}
	var lock sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("POST /control", func(w http.ResponseWriter, r *http.Request) {
		var c ops.Call
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 210<<10))
		dec.DisallowUnknownFields()
		if r.Host != "guard" || dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid request", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
		defer cancel()
		if c.Job.Action != "status" {
			lock.Lock()
			defer lock.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		if ctx.Err() != nil {
			_ = json.NewEncoder(w).Encode(ops.Refuse("请求过期"))
			return
		}
		_ = json.NewEncoder(w).Encode(g.runLocal(ctx, c))
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 16 * time.Second, IdleTimeout: 8 * time.Second, MaxHeaderBytes: 4096}
	go func() { _ = srv.Serve(l) }()
	return func() { _ = srv.Close() }, nil
}
