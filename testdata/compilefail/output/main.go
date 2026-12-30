package main

import "github.com/RajaARK99/goflow"

func main() {
	var f func(*goflow.Context, int) (string, error) = func(*goflow.Context, int) (string, error) { return 5, nil }
	goflow.Procedure().Handler(f)
}
