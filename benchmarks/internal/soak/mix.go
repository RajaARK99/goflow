package soak

import (
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func mix(duration time.Duration, workers int) bool {
	tokens := make([]string, manyTokens)
	for i := range tokens {
		tokens[i], _ = jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"iss": issuer, "aud": issuer, "sub": fmt.Sprintf("user%d", i), "exp": time.Now().Add(duration + time.Hour).Unix(),
		}).SignedString(secret)
	}
	all := kinds()
	total := 0
	for _, k := range all {
		total += k.share
	}
	client := &http.Client{Timeout: requestTimeout, Transport: &http.Transport{MaxIdleConnsPerHost: workers * 2}}
	var failures atomic.Int64
	done := make(chan struct{})
	var wg sync.WaitGroup
	var ws []*worker
	for i := range workers {
		w := &worker{client: client, rnd: rand.New(rand.NewPCG(uint64(i), 1)), tokens: tokens, mu: new(sync.Mutex)}
		ws = append(ws, w)
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				n := w.rnd.IntN(total)
				for _, k := range all {
					if n -= k.share; n < 0 {
						k.count.Add(1)
						if err := k.do(w); err != nil && failures.Add(1) <= shownFailures {
							log.Printf("%s: %v", k.name, err)
						}
						break
					}
				}
			}
		})
	}

	fmt.Printf("%6s %10s %8s %8s %8s | %8s %8s %9s %6s %6s %7s\n", "minute", "requests", "p50 us", "p99 us", "max ms", "heap KB", "objects", "memory KB", "gorout", "files", "uploads")
	start, every := time.Now(), min(time.Minute, duration/reports)
	var heap, objects []float64
	var last stats
	for time.Since(start) < duration {
		time.Sleep(every)
		var took []time.Duration
		for _, w := range ws {
			w.mu.Lock()
			took = append(took, w.took...)
			w.took = w.took[:0]
			w.mu.Unlock()
		}
		slices.Sort(took)
		n := int64(0)
		for _, k := range all {
			n += k.count.Load()
		}
		last = readStats()
		heap = append(heap, float64(last.HeapKB))
		objects = append(objects, float64(last.Objects))
		if len(took) > 0 {
			fmt.Printf("%6.1f %10d %8d %8d %8d | %8d %8d %9d %6d %6d %7d\n", time.Since(start).Minutes(), n,
				took[len(took)/2].Microseconds(), took[len(took)*p99/percent].Microseconds(), took[len(took)-1].Milliseconds(),
				last.HeapKB, last.Objects, last.ResidentKB, last.Goroutines, last.Files, last.Uploads)
		}
	}
	close(done)
	wg.Wait()
	client.CloseIdleConnections()
	time.Sleep(settleTime)
	idle := readStats()

	for _, k := range all {
		fmt.Printf("%-10s %d\n", k.name, k.count.Load())
	}
	fmt.Printf("failures: %d\nidle: %+v\n", failures.Load(), idle)
	return failures.Load() == 0 && idle.Goroutines < maxIdleRoutines && idle.Files < maxIdleFiles &&
		idle.Uploads == 0 && idle.Listeners == 0 && flat(heap, objects, duration)
}

// flat reports whether the memory of the server stopped growing once its
// caches were full. Uploads under way add megabytes to single measurements,
// so the lowest heap counts, and the usual number of objects.
func flat(heap, objects []float64, duration time.Duration) bool {
	if duration < minJudged {
		fmt.Printf("memory: a run of less than %v is too short to judge it\n", minJudged)
		return true
	}
	compare := func(what string, values []float64, of func([]float64) float64, limit float64) bool {
		rest := values[len(values)/fillingFraction:]
		half := len(rest) / 2
		a, b := of(rest[:half]), of(rest[half:])
		growth := (b - a) / a * percent
		fmt.Printf("%s: %.0f, later %.0f (%+.1f%%)\n", what, a, b, growth)
		return growth < limit
	}
	lowest := compare("lowest heap in KB", heap, slices.Min[[]float64], maxHeapGrowth)
	usual := compare("median number of objects", objects, median, maxObjectGrowth)
	return lowest && usual
}

func median(v []float64) float64 {
	v = slices.Clone(v)
	slices.Sort(v)
	if len(v) == 0 {
		return 0
	}
	return v[len(v)/2]
}
