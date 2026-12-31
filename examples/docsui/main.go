package main

import (
	_ "embed"
	"log"
	"net/http"

	"github.com/RajaARK99/goflow"
)

//go:embed reference.html
var referencePage []byte // swagger.html is the same for Swagger UI

func main() {
	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
		Path:    "/openapi.json",
		Title:   "Users API",
		Version: "1.0.0",
	}))
	api.GET("/docs", func(ctx *goflow.Context) error {
		return ctx.Bytes(http.StatusOK, "text/html; charset=utf-8", referencePage)
	}, goflow.Hidden())

	if err := api.Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
