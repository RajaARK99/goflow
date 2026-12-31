package goflow

import "time"

// Limits and defaults, in one place so that they can be compared. The options
// that change them are named where there are any.
const (
	// Sizes in bytes.
	defaultMaxBody      = 1 << 20  // WithMaxBodyBytes, MaxBodyBytes
	defaultMaxUpload    = 32 << 20 // for forms with files: the same options
	defaultUploadMemory = 1 << 20  // WithUploadMemory
	maxFormText         = 1 << 20  // all texts of a form together
	maxFileName         = 255      // longer names are cut
	sniffedBytes        = 512      // what http.DetectContentType looks at
	maxFirstBuffer      = 1 << 20  // for a body whose length only the client says
	maxPooledBuffer     = 64 << 10 // larger buffers are not kept
	slowestBody         = 16 << 10 // per second; enough to go on after the time for the body
	deadlineStep        = 64 << 10 // read between two extensions of the deadline
	maxParts            = 100      // fields and files of a form

	// Times.
	defaultBodyTimeout = 30 * time.Second // WithBodyTimeout
	headerTimeout      = 5 * time.Second
	idleTimeout        = 60 * time.Second
	stopTimeout        = 10 * time.Second // for running requests, when Run stops
	streamPoll         = 5 * time.Millisecond

	defaultHeartbeat    = 15 * time.Second // between two signs of life in a stream
	defaultEventTimeout = 10 * time.Second // for a client to accept an event

	// Others.
	inlineParams = 5  // path parameters that need no extra memory
	callerDepth  = 8  // stack frames searched for the place of a registration
	etagBytes    = 16 // of a SHA-256 hash
)

// Boundaries of the classes of HTTP status codes.
const (
	minFinalStatus   = 200 // below are informational responses
	maxSuccess       = 299
	minError         = 400
	minServerError   = 500
	maxError         = 599
	maxStatus        = 999
	statusClientGone = 499 // a common convention in access logs
)
