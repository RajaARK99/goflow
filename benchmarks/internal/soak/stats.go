package soak

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// stats is what the server knows about itself, after a garbage collection.
type stats struct {
	HeapKB     int `json:"heapKB"`
	Objects    int `json:"objects"`
	ResidentKB int `json:"residentKB"`
	Goroutines int `json:"goroutines"`
	Files      int `json:"files"`
	Uploads    int `json:"uploads"`
	Listeners  int `json:"listeners"`
}

func residentKB() int {
	b, _ := os.ReadFile("/proc/self/status")
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			n, _ := strconv.Atoi(strings.Fields(v)[0])
			return n
		}
	}
	return 0
}

func readStats() (s stats) {
	res, err := http.Get(base + "/stats")
	if err != nil {
		log.Print(err)
		return s
	}
	defer res.Body.Close()
	_ = json.NewDecoder(res.Body).Decode(&s)
	return s
}
