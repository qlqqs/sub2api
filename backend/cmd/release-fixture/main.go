// A synthetic server for release tests. It has no database or upstream credentials.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/graceful"
)

var version = "v1"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-graceful-check" {
		fmt.Println("sub2api-graceful-v1")
		return
	}
	if graceful.ShouldSupervise() {
		exe, _ := os.Executable()
		os.Exit(graceful.RunSupervisor(graceful.SupervisorConfig{ExecutablePath: exe, ResolveAddress: func() string { return ":8080" }, ReadyTimeout: 5 * time.Second}))
	}
	if version == "broken" {
		os.Exit(42)
	}
	rt, err := graceful.InitRuntime()
	if err != nil {
		panic(err)
	}
	defer rt.Close()
	boot := version + "-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Sub2API-Boot-ID", boot)
		fmt.Fprint(w, version)
	})
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		for i := 0; i < 80; i++ {
			fmt.Fprintf(w, "data: %s-%d\n\n", version, i)
			f.Flush()
			time.Sleep(250 * time.Millisecond)
		}
		fmt.Fprint(w, "data: DONE\n\n")
		f.Flush()
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, version) })
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(rt.Listener()) }()
	if err = rt.NotifyReady(); err != nil {
		panic(err)
	}
	sig := rt.WaitShutdown()
	if sig.Mode == graceful.ModeBlueGreenDrain {
		rt.PrepareBlueGreenDrain(srv, sig)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
