package main

import (
	_ "embed"
	"log"
	"net/http"

	"github.com/RajaARK99/goflow"
)

//go:embed reference.html
var referencePage []byte // the application's own copy of 13.1 or 13.2

func main() {
	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
		Path:    "/openapi.json",
		Title:   "Users API",
		Version: "1.0.0",
	}))
	api.GET("/docs", func(ctx *goflow.Context) error {
		return ctx.Bytes(http.StatusOK, "text/html; charset=utf-8", referencePage)
	}, goflow.Hidden())

	if err := api.Finalize(); err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe(":8080", api))
}
