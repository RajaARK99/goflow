package jwtauth

import "time"

// Limits, in one place so that they can be compared.
const (
	maxToken  = 8 << 10 // bytes
	maxLeeway = 5 * time.Minute

	// Smallest keys that are accepted.
	minSecretBytes = 32
	minRSABits     = 2048
	minRSAExponent = 3

	// Tokens that were found valid.
	maxRemembered  = 10_000
	rememberedTime = time.Minute
	maxLooked      = 4 // entries examined for old ones when a token is added

	// The keys of a provider.
	freshTime     = time.Hour
	usableTime    = 24 * time.Hour // if the provider cannot be reached
	retryTime     = 10 * time.Second
	clientTimeout = 10 * time.Second // of the default client
	fetchTimeout  = 30 * time.Second // of any client
	maxKeySet     = 1 << 20          // bytes
)
