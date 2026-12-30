package main

import (
	"fmt"

	"github.com/RajaARK99/goflow/z"
)

type Signup struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Confirm  string `json:"confirm"`
}

var SignupSchema = z.Object(
	z.Field("name", z.String("Name must be text").Min(2, "Name is too short")),
	z.Field("password", z.String().Min(8).Error(func(iss z.Issue) string {
		return fmt.Sprintf("Use at least %v characters", iss.Minimum)
	})),
	z.Field("confirm", z.String()),
).Refine(func(s Signup) bool { return s.Password == s.Confirm }, "Passwords do not match").Path("confirm")

func main() {
	signups, err := z.Compile[Signup](SignupSchema)
	if err != nil {
		panic(err)
	}
	_, err = signups.Parse([]byte(`{"name":"A","password":"secret","confirm":"x"}`))
	fmt.Println(err)
}
