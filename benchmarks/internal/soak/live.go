package soak

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

func live(conns int, server *exec.Cmd) bool {
	before := readStats()
	var open, received, ended, broken atomic.Int64
	var mu sync.Mutex
	var delays []time.Duration
	start := time.Now()
	var wg sync.WaitGroup
	limit := make(chan struct{}, openAtOnce)
	for range conns {
		limit <- struct{}{}
		wg.Go(func() {
			c, err := net.Dial("tcp", address)
			if err == nil {
				_, err = io.WriteString(c, "GET /live HTTP/1.1\r\nHost: "+address+"\r\n\r\n")
			}
			<-limit
			if err != nil {
				log.Print(err)
				broken.Add(1)
				return
			}
			defer c.Close()
			r := bufio.NewReaderSize(c, headerBuffer)
			res, err := http.ReadResponse(r, nil)
			if err != nil || res.StatusCode != http.StatusOK {
				broken.Add(1)
				return
			}
			open.Add(1)
			lines := bufio.NewReaderSize(res.Body, lineBuffer)
			next := 0
			var own []time.Duration
			for {
				line, err := lines.ReadString('\n')
				if err == io.EOF {
					ended.Add(1) // the server finished the response properly
					break
				}
				if err != nil {
					broken.Add(1)
					break
				}
				if data, ok := strings.CutPrefix(line, "data: "); ok {
					var t tick
					if json.Unmarshal([]byte(data), &t) != nil || next != 0 && t.N != next {
						broken.Add(1)
					}
					next = t.N + 1
					own = append(own, time.Since(time.UnixMicro(t.At)))
					received.Add(1)
				}
			}
			mu.Lock()
			delays = append(delays, own...)
			mu.Unlock()
		})
	}
	for int(open.Load()+broken.Load()) < conns && time.Since(start) < openTimeout {
		time.Sleep(openPoll)
	}
	opened := time.Since(start)
	time.Sleep(time.Second)
	during := readStats()
	fmt.Printf("%d connections opened in %v, %d failed\n", open.Load(), opened.Round(time.Millisecond), broken.Load())
	fmt.Printf("server: %d KB of memory before, %d KB now: %.1f KB for each connection; %d goroutines\n",
		before.ResidentKB, during.ResidentKB, float64(during.ResidentKB-before.ResidentKB)/float64(conns), during.Goroutines)

	var busy []time.Duration
	for range rounds { // ordinary requests must stay fast meanwhile
		res, err := http.Post(base+"/say", "text/plain", nil)
		if err != nil {
			log.Print(err)
			return false
		}
		res.Body.Close()
		time.Sleep(pauseAfterEvent)
		t := time.Now()
		if res, err := http.Post(base+"/orders", "application/json", strings.NewReader(orderJSON(1, "SKU"))); err == nil {
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			busy = append(busy, time.Since(t))
		}
		time.Sleep(pauseAfterOrder)
	}
	want := open.Load() * rounds
	fmt.Printf("events: %d of %d arrived\n", received.Load(), want)
	slices.Sort(busy)
	fmt.Printf("an ordinary request meanwhile: median %v, slowest %v\n", busy[len(busy)/2].Round(time.Microsecond), busy[len(busy)-1].Round(time.Microsecond))

	start = time.Now()
	_ = server.Process.Signal(syscall.SIGTERM)
	wg.Wait()
	fmt.Printf("server asked to stop: all streams ended after %v, %d of them properly, %d broken\n", time.Since(start).Round(time.Millisecond), ended.Load(), broken.Load())
	slices.Sort(delays)
	if len(delays) == 0 {
		return false
	}
	at := func(p int) time.Duration { return delays[(len(delays)-1)*p/percent].Round(shownPrecision) }
	fmt.Printf("time until an event arrives: median %v, 99%% %v, slowest %v\n", at(percent/2), at(p99), at(percent))
	return broken.Load() == 0 && received.Load() == want && ended.Load() == open.Load()
}
