// Package main must not compile: a rule does not fit its field.
package main

import "github.com/RajaARK99/goflow/z"

type user struct {
	Name string `json:"name"`
}

func main() {
	z.For(func(u *user, r *z.Rules) { r.Int(&u.Name) })
}
