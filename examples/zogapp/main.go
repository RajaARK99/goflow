package main

import (
	"log"
	"net/http"

	z "github.com/Oudwins/zog"

	"github.com/RajaARK99/goflow"
	zogadapter "github.com/RajaARK99/goflow/adapters/zog"
)

type SignupInput struct {
	Email string `json:"email"`
	Age   int    `json:"age"`
}

type SignupOutput struct {
	Accepted bool `json:"accepted"`
}

var signupSchema = z.Struct(z.Shape{
	"Email": z.String().Email().Required(),
	"Age":   z.Int().GTE(18).Required(),
}).Strict()

var signup = goflow.Procedure().
	InputExternal(zogadapter.Struct[SignupInput](signupSchema)).
	Handler(func(ctx *goflow.Context, in SignupInput) (SignupOutput, error) {
		return SignupOutput{Accepted: true}, nil
	})

func main() {
	api := goflow.New()
	api.POST("/signup", signup)
	if err := api.Finalize(); err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe(":8080", api))
}
