package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"palconsole/internal/panel"
)

func main() {
	syscall.Umask(0077)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	cfg, e := panel.FromEnv()
	if e != nil {
		return e
	}
	socket := filepath.Join(cfg.Dir, "control.sock")
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "claim", "reset-owner":
			if os.Args[1] == "reset-owner" && (len(os.Args) != 3 || os.Args[2] != "--confirm") {
				return errors.New("会撤销服主会话，请确认后使用 reset-owner --confirm")
			}
			c, e := net.DialTimeout("unix", socket, 3*time.Second)
			if e != nil {
				return e
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(8 * time.Second))
			if _, e = fmt.Fprint(c, os.Args[1]); e != nil {
				return e
			}
			res, e := io.ReadAll(io.LimitReader(c, 1024))
			if e != nil {
				return e
			}
			if !strings.HasPrefix(string(res), "ok ") {
				return errors.New("请检查服主是否已绑定以及面板账本状态")
			}
			fmt.Println(strings.TrimPrefix(string(res), "ok "))
			return nil
		case "enable-owner":
			if len(os.Args) != 3 || os.Args[2] != "--confirm" {
				return errors.New("use enable-owner --confirm with a provisioning record on stdin")
			}
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 16384))
			if err != nil {
				return err
			}
			return panel.ConfigureOwner(cfg, b)
		case "health":
			listenHost, port, e := net.SplitHostPort(cfg.Listen)
			if e != nil {
				return e
			}
			if listenHost == "0.0.0.0" || listenHost == "" {
				listenHost = "127.0.0.1"
			} else if listenHost == "::" {
				listenHost = "::1"
			}
			scheme := "http"
			tr := &http.Transport{}
			if cfg.Transport == "https" {
				scheme = "https"
				data, e := os.ReadFile(cfg.TLSCert)
				if e != nil {
					return e
				}
				pool, _ := x509.SystemCertPool()
				if pool == nil {
					pool = x509.NewCertPool()
				}
				pool.AppendCertsFromPEM(data)
				host, _, _ := strings.Cut(strings.TrimPrefix(cfg.Base, "https://"), "/")
				if h, _, e := net.SplitHostPort(host); e == nil {
					host = h
				}
				tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: strings.Trim(host, "[]"), RootCAs: pool}
			}
			client := &http.Client{Transport: tr, Timeout: 4 * time.Second}
			r, e := client.Get(scheme + "://" + net.JoinHostPort(listenHost, port) + "/healthz")
			if e != nil {
				return e
			}
			defer r.Body.Close()
			if r.StatusCode != 200 {
				return errors.New("health check failed")
			}
			return nil
		case "version":
			fmt.Println(panel.Version)
			return nil
		default:
			return errors.New("usage: pal-console [claim | reset-owner --confirm | health | version]")
		}
	}
	app, e := panel.New(cfg)
	if e != nil {
		return e
	}
	defer app.Close()
	if fi, e := os.Lstat(socket); e == nil && fi.Mode()&os.ModeSocket != 0 {
		if e = os.Remove(socket); e != nil {
			return e
		}
	}
	control, e := net.Listen("unix", socket)
	if e != nil {
		return e
	}
	defer control.Close()
	if e = os.Chmod(socket, 0600); e != nil {
		return e
	}
	go func() {
		for {
			c, e := control.Accept()
			if e != nil {
				return
			}
			func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				buf := make([]byte, 64)
				n, e := c.Read(buf)
				if e != nil {
					return
				}
				cmd := string(buf[:n])
				if cmd != "claim" && cmd != "reset-owner" {
					return
				}
				code, e := app.IssueOwner(cmd == "reset-owner")
				if e == nil {
					_, _ = fmt.Fprint(c, "ok "+code)
				}
			}()
		}
	}()
	srv := &http.Server{Addr: cfg.Listen, Handler: app, ReadHeaderTimeout: 6 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 150 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 32768, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}, ErrorLog: log.New(io.Discard, "", 0)}
	signals, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	srv.BaseContext = func(_ net.Listener) context.Context { return signals }
	defer cancel()
	done := make(chan error, 1)
	go func() {
		if cfg.Transport == "https" {
			done <- srv.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
		} else {
			done <- srv.ListenAndServe()
		}
	}()
	app.Start()
	log.Printf("Pal Console %s · %s · 初始化凭证请在容器内运行 /pal-console claim", panel.Version, cfg.Transport)
	select {
	case <-signals.Done():
		ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
		defer stop()
		if e = srv.Shutdown(ctx); e != nil {
			return srv.Close()
		}
		return nil
	case e := <-done:
		return e
	}
}
