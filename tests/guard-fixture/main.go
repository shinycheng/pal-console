// Offline test binary, refuses to run without a fixture marker.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

const base = "/pal/Package/Pal/Saved"
const id = "12344321123443211234432112344321"
const dir = base + "/SaveGames/0/" + id
const ini = base + "/Config/LinuxServer"

func put(f, s string) {
	if e := os.WriteFile(f, []byte(s), 0600); e != nil {
		log.Fatal(e)
	}
}
func save() {
	for _, n := range []string{"Level.sav", "LevelMeta.sav"} {
		put(dir+"/"+n, fmt.Sprint("synthetic test save ", time.Now().UnixNano()))
	}
}
func main() {
	if _, e := os.Stat("/run/guard-fixture"); e != nil {
		log.Fatal("missing fixture isolation marker")
	}
	if len(os.Args) > 1 && os.Args[1] == "seed" {
		if _, e := os.Stat(base + "/SaveGames"); !os.IsNotExist(e) {
			log.Fatal("not empty")
		}
		os.MkdirAll(dir, 0700)
		os.MkdirAll(ini, 0700)
		put(ini+"/GameUserSettings.ini", "DedicatedServerName="+id+"\n")
		put(ini+"/PalWorldSettings.ini", "[/Script/Pal.PalGameWorldSettings]\n"+`OptionSettings=(AdminPassword="demo-fixture",ServerPassword="join-demo",RESTAPIEnabled=True,RESTAPIPort=8212,RCONEnabled=False)`)
		save()
		return
	}
	st := time.Now()
	n, _ := os.ReadFile("/tmp/runs")
	run, _ := strconv.Atoi(string(n))
	run++
	put("/tmp/runs", strconv.Itoa(run))
	fmt.Println("TEST running process", run)
	udp, err := net.ListenPacket("udp", "127.0.0.1:8211")
	if err != nil {
		log.Fatal(err)
	}
	defer udp.Close()
	var state atomic.Int32
	mode := os.Getenv("SCENARIO")
	if mode == "crash" && run == 1 {
		go func() { time.Sleep(13 * time.Second); os.Exit(35) }()
	}
	if mode == "loop" {
		go func() { time.Sleep(2 * time.Second); os.Exit(35) }()
	}
	if run == 1 && (mode == "lost" || mode == "transient" || mode == "stalled") {
		go func() {
			time.Sleep(18 * time.Second)
			if mode == "lost" {
				if err := os.Mkdir(dir+"/world_save_bak", 0700); err != nil {
					log.Fatal(err)
				}
				state.Store(1)
				fmt.Println("TEST simulated unloaded world")
			}
			if mode == "transient" {
				state.Store(2)
				time.Sleep(31 * time.Second)
				state.Store(0)
			}
			if mode == "stalled" {
				state.Store(3)
				fmt.Println("TEST stopped auto-saving")
			}
		}()
	}
	go func() {
		for range time.Tick(15 * time.Second) {
			if state.Load() == 0 {
				save()
			}
		}
	}()
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGTERM)
		<-stop
		if state.Load() == 4 {
			fmt.Println("UNSAFE WRITE: interrupted save")
		}
		fmt.Println("TEST child terminated", state.Load())
		os.Exit(0)
	}()
	http.HandleFunc("/v1/api/", func(w http.ResponseWriter, r *http.Request) {
		_, pw, ok := r.BasicAuth()
		if !ok || pw != "demo-fixture" {
			w.WriteHeader(401)
			return
		}
		name := filepath.Base(r.URL.Path)
		s := state.Load()
		if r.Method == "POST" {
			if s == 1 || s == 2 {
				fmt.Println("UNSAFE WRITE")
				w.WriteHeader(500)
				return
			}
			if name == "save" {
				fmt.Println("TEST explicit save", s)
				if mode == "slow" || mode == "late" {
					if !state.CompareAndSwap(0, 4) {
						fmt.Println("UNSAFE WRITE: repeated save while pending")
						w.WriteHeader(409)
						return
					}
					if os.Mkdir(dir+"/world_save_temp", 0700) != nil {
						w.WriteHeader(500)
						return
					}
					go func() {
						delay := 31 * time.Second
						if mode == "late" {
							delay = 116 * time.Second
						}
						time.Sleep(delay)
						save()
						if e := os.Remove(dir + "/world_save_temp"); e != nil {
							log.Fatal(e)
						}
						fmt.Println("TEST slow commit finished")
						state.Store(0)
					}()
					w.WriteHeader(200)
					return
				}
				save()
				state.Store(0)
			} else if name == "shutdown" {
				if s == 4 {
					fmt.Println("UNSAFE WRITE")
					w.WriteHeader(500)
					return
				}
				fmt.Println("TEST shutdown")
				go func() { time.Sleep(500 * time.Millisecond); os.Exit(0) }()
			} else {
				w.WriteHeader(404)
				return
			}
			w.WriteHeader(200)
			return
		}
		if s == 2 {
			w.WriteHeader(503)
			return
		}
		info := map[string]any{"version": "test"}
		m := map[string]any{"maxplayernum": 32, "uptime": int(time.Since(st).Seconds())}
		if s != 1 {
			info["worldguid"] = id
			m["serverfps"] = 59
			m["currentplayernum"] = 0
		}
		json.NewEncoder(w).Encode(map[string]any{"info": info, "metrics": m, "players": map[string]any{"players": []any{}}}[name])
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8212", nil))
}
