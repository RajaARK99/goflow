// Command load measures the contestants over real connections. It starts
// each server as a process of its own and prints one line per run.
//
// The client keeps a fixed number of connections busy and does as little
// work as possible: it sends prepared bytes and only reads the length of the
// response.
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/RajaARK99/goflow/benchmarks/internal/payload"
)

const (
	addr = "127.0.0.1:18090"

	defaultRounds = 5
	defaultWarm   = 2 * time.Second
	defaultTime   = 5 * time.Second
	defaultSize   = 1 << 10 // bytes

	startAttempts = 100
	startPause    = 50 * time.Millisecond
	readBuffer    = 8 << 10
	expectedCount = 1 << 16 // requests of one connection

	median, p95, p99 = .5, .95, .99
	perMicrosecond   = float64(time.Microsecond)
)

func main() {
	server := flag.String("server", "", "path of the server binary")
	kinds := flag.String("kinds", "goflow,goflow-input,nethttp,chi,echo,bunrouter,fiber,fiber-immutable", "contestants")
	conns := flag.String("conns", "1,64,256", "numbers of connections")
	rounds := flag.Int("rounds", defaultRounds, "rounds; the contestants alternate within a round")
	warm := flag.Duration("warm", defaultWarm, "warm-up of each run")
	dur := flag.Duration("dur", defaultTime, "measured time of each run")
	size := flag.Int("size", defaultSize, "size of the body")
	flag.Parse()

	body := payload.JSON(payload.New(*size))
	req := fmt.Appendf(nil, "POST /orders HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", addr, len(body), body)
	fmt.Printf("round conns kind requests/s p50_us p95_us p99_us\n")
	for round := range *rounds {
		for _, c := range strings.Split(*conns, ",") {
			n, err := strconv.Atoi(c)
			if err != nil {
				log.Fatal(err)
			}
			ks := strings.Split(*kinds, ",")
			for i := range ks { // another order in every round
				kind := ks[(i+round)%len(ks)]
				lat := run(*server, kind, req, len(body), n, *warm, *dur)
				slices.Sort(lat)
				at := func(q float64) float64 {
					return float64(lat[int(q*float64(len(lat)-1))].Nanoseconds()) / perMicrosecond
				}
				fmt.Printf("%d %d %s %.0f %.1f %.1f %.1f\n", round+1, n, kind, float64(len(lat))/dur.Seconds(), at(median), at(p95), at(p99))
			}
		}
	}
}

func run(server, kind string, req []byte, want, conns int, warm, dur time.Duration) []time.Duration {
	cmd := exec.Command(server, "-addr", addr, "-kind", kind)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	for range startAttempts {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			break
		}
		time.Sleep(startPause)
	}

	start := time.Now().Add(warm)
	end := start.Add(dur)
	all := make([][]time.Duration, conns)
	var wg sync.WaitGroup
	for i := range conns {
		wg.Go(func() {
			c, err := net.Dial("tcp", addr)
			if err != nil {
				log.Fatal(err)
			}
			defer c.Close()
			r := bufio.NewReaderSize(c, readBuffer)
			lat := make([]time.Duration, 0, expectedCount)
			for {
				t := time.Now()
				if t.After(end) {
					break
				}
				if _, err := c.Write(req); err != nil {
					log.Fatal(err)
				}
				if err := read(r, want); err != nil {
					log.Fatalf("%s: %v", kind, err)
				}
				if done := time.Now(); t.After(start) && done.Before(end) {
					lat = append(lat, done.Sub(t))
				}
			}
			all[i] = lat
		})
	}
	wg.Wait()
	return slices.Concat(all...)
}

// read consumes one response, which must have status 200 and want bytes.
func read(r *bufio.Reader, want int) error {
	line, err := r.ReadSlice('\n')
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(line, []byte("HTTP/1.1 200")) {
		return fmt.Errorf("response %q", line)
	}
	length := -1
	for {
		line, err := r.ReadSlice('\n')
		if err != nil {
			return err
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			break
		}
		if name, value, _ := bytes.Cut(line, []byte(":")); bytes.EqualFold(name, []byte("Content-Length")) {
			length, _ = strconv.Atoi(string(bytes.TrimSpace(value)))
		}
	}
	if length != want {
		return fmt.Errorf("content length %d, want %d", length, want)
	}
	_, err = r.Discard(length)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return err
}
