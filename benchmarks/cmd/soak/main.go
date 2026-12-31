// Command soak looks for problems that short tests do not show. It needs
// Linux:
//
//	soak -test mix -for 1h       # many kinds of requests; does memory grow?
//	soak -test live -conns 10000 # many open streams; does every event arrive?
package main

import (
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/RajaARK99/goflow/benchmarks/internal/soak"
)

const (
	defaultWorkers = 16
	defaultConns   = 10_000
)

func main() {
	test := flag.String("test", "mix", "mix, live, or server")
	duration := flag.Duration("for", time.Hour, "duration of mix")
	workers := flag.Int("workers", defaultWorkers, "workers of mix")
	conns := flag.Int("conns", defaultConns, "connections of live")
	flag.Parse()

	var err error
	server := []string{"-test", "server"}
	switch *test {
	case "server":
		err = soak.Serve()
	case "mix":
		err = soak.Mix(server, *duration, *workers)
	case "live":
		err = soak.Live(server, *conns)
	default:
		err = fmt.Errorf("unknown test %q", *test)
	}
	if err != nil {
		log.Fatal("FAILED: ", err)
	}
	if *test != "server" {
		fmt.Println("PASSED")
	}
}
