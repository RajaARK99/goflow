package main

import "github.com/RajaARK99/goflow"

type in struct{ Name string }

func main() {
	goflow.Procedure().Handler(func(_ *goflow.Context, v in) (string, error) { return v.Nmae, nil })
}
