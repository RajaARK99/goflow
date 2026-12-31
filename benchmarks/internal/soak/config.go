package soak

import (
	"strings"
	"time"
)

const (
	address = "127.0.0.1:8099"
	base    = "http://" + address

	startAttempts = 100
	startPause    = 50 * time.Millisecond

	kilobyte = 1 << 10
	percent  = 100
)

// Limits and settings of the server under test.
const (
	secretBytes        = 32
	requestsPerSecond  = 5 // of one client, for the route with a rate limit
	listenerBuffer     = 8 // events that a slow listener may be behind
	orderTimeout       = time.Minute
	issuer             = "soak" // also the audience
	collectionsPerStat = 2      // a sync.Pool is emptied by the second one
)

// The mix of requests.
const (
	requestTimeout  = 30 * time.Second
	streamTimeout   = 10 * time.Second
	itemsPerOrder   = 25  // about 1 KB of JSON
	brokenOrderSize = 700 // bytes of an order that is cut off
	maxUserID       = 1e8
	fileSize        = 2 << 20
	partialFile     = 1200 << 10 // what a client sends before it disappears
	manyTokens      = 30_000     // more than the server remembers
	highestOctet    = 256
	firstOctets     = 99
	shownFailures   = 20
	reports         = 20 // at least, in a short run
	settleTime      = 3 * time.Second

	p99 = 99
	// What a passed run may show at most.
	maxHeapGrowth   = 10.0             // percent, of the lowest heap
	maxObjectGrowth = 5.0              // percent, of the median number of objects
	minJudged       = 10 * time.Minute // before that, caches are still filling
	maxIdleRoutines = 20
	maxIdleFiles    = 20
	fillingFraction = 3 // the first third of a run is for filling caches
)

// Shares of the kinds of requests.
const (
	shareOrder     = 700
	shareInvalid   = 100
	shareRefused   = 50
	shareMissing   = 30
	shareToken     = 50
	shareLimited   = 40
	shareError     = 5
	sharePanic     = 5
	shareUpload    = 3
	shareCutOff    = 5
	shareStream    = 6
	shareWebSocket = 6
)

// Many streams at the same time.
const (
	rounds          = 60 // events for every stream
	openAtOnce      = 200
	openTimeout     = 2 * time.Minute
	openPoll        = 10 * time.Millisecond
	pauseAfterEvent = 200 * time.Millisecond
	pauseAfterOrder = 800 * time.Millisecond
	headerBuffer    = 512
	lineBuffer      = 256
	shownPrecision  = 100 * time.Microsecond
)

var secret = []byte(strings.Repeat("s", secretBytes))
