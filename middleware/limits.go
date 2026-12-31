package middleware

import (
	"net/http"
	"time"
)

// Limits, in one place so that they can be compared.
const (
	minCompressed  = 1 << 10 // bytes from which compression is worth its time
	maxRequestID   = 128     // characters of an incoming request ID
	storeTimeout   = 100 * time.Millisecond
	minFinalStatus = http.StatusOK // below are informational responses

	// The memory of the rate limiter. Clients beyond maxClients push out others.
	maxClients  = 100_000
	shards      = 64
	maxPerShard = maxClients / shards
	// When a client is added, up to maxLooked entries are examined for ones
	// that no longer matter, or enoughLooked if those still do.
	maxLooked    = 16
	enoughLooked = 8

	bits64      = 64 // for strconv
	ipv6Network = 64 // bits; a client usually has all of such a network
	cacheLine   = 64 // bytes
	shardFields = 16 // bytes of a shard without its padding
)
