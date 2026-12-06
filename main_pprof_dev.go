//go:build !mygo_noinspector

package main

import (
	"log"
	"net"
	"net/http"
	_ "net/http/pprof" // registers /debug/pprof on the default mux in dev builds
	"os"
	"slices"
	"strconv"
)

func init() {
	if addr := os.Getenv("LANFLOW_PPROF"); addr != "" {
		if host, port, err := net.SplitHostPort(addr); err == nil && slices.Contains(os.Args[1:], "--service") {
			if n, err := strconv.Atoi(port); err == nil {
				addr = net.JoinHostPort(host, strconv.Itoa(n+1))
			}
		}
		go func() {
			if err := http.ListenAndServe(addr, nil); err != nil {
				log.Printf("lanflow: pprof: %v", err)
			}
		}()
	}
}
