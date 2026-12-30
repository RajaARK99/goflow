package main

import "github.com/RajaARK99/goflow"

func main() {
	goflow.New().GET("/", "not a handler")
}
