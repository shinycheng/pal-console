// Standalone test fixture. Keep on a temporary, internal Docker network.
// It is never included in the production image or Compose project.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"palconsole/internal/sim"
)

func main() {
	s := sim.New()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			http.NotFound(w, r)
			return
		}
		res, e := s.RoundTrip(r)
		if e != nil {
			http.Error(w, "simulated error", 500)
			return
		}
		defer res.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
		if r.Method == "POST" {
			fmt.Println("One simulated write", res.StatusCode)
		}
	})
	srv := http.Server{Addr: ":19000", Handler: h, ErrorLog: log.New(io.Discard, "", 0), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 12 * time.Second}
	if e := srv.ListenAndServe(); e != nil {
		log.Fatal(e)
	}
}
