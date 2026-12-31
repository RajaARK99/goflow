// Command server runs one contestant for the end-to-end benchmark.
package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/gofiber/fiber/v3"

	"github.com/RajaARK99/goflow/benchmarks"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18090", "address")
	kind := flag.String("kind", "goflow", "goflow, goflow-input, nethttp, chi, echo, bunrouter, fiber, or fiber-immutable")
	flag.Parse()
	switch *kind {
	case "goflow":
		log.Fatal(http.ListenAndServe(*addr, benchmarks.Goflow()))
	case "nethttp":
		log.Fatal(http.ListenAndServe(*addr, benchmarks.NetHTTP()))
	case "goflow-input":
		log.Fatal(http.ListenAndServe(*addr, benchmarks.GoflowInput()))
	case "chi":
		log.Fatal(http.ListenAndServe(*addr, benchmarks.Chi()))
	case "echo":
		log.Fatal(http.ListenAndServe(*addr, benchmarks.Echo()))
	case "bunrouter":
		log.Fatal(http.ListenAndServe(*addr, benchmarks.Bunrouter()))
	case "fiber", "fiber-immutable":
		app := benchmarks.Fiber(*kind == "fiber-immutable")
		log.Fatal(app.Listen(*addr, fiber.ListenConfig{DisableStartupMessage: true}))
	}
	log.Fatalf("unknown kind %q", *kind)
}
