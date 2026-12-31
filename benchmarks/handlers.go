// Package benchmarks compares Goflow with other ways to do the same work. It
// is a module of its own, so that the competitors are not dependencies of
// Goflow. See README.md for how to run it and what the results mean.
package benchmarks

import (
	"io"
	"log"
	"net/http"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/benchmarks/internal/payload"
	"github.com/go-chi/chi/v5"
	"github.com/gofiber/fiber/v3"
	"github.com/labstack/echo/v5"
	"github.com/uptrace/bunrouter"
)

// All handlers answer POST /orders by validating the order and returning it.

const maxBody = 1 << 20

// Goflow validates the input and the output.
func Goflow() http.Handler {
	r := goflow.New(goflow.WithMaxBodyBytes(maxBody))
	r.POST("/orders", goflow.Procedure().Input(payload.Schema).Output(payload.Schema).
		Handler(func(_ *goflow.Context, in payload.Order) (payload.Order, error) { return in, nil }))
	if err := r.Finalize(); err != nil {
		log.Fatal(err)
	}
	return r
}

// ByHand is a plain net/http handler. It validates the input and does not
// check the output.
func ByHand(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "body", http.StatusBadRequest)
		return
	}
	o, err := payload.Decode(data)
	if err != nil {
		http.Error(w, "invalid", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(payload.JSON(o))
}

// NetHTTP serves ByHand with ServeMux.
func NetHTTP() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /orders", ByHand)
	return m
}

// Bunrouter serves ByHand with bunrouter.
func Bunrouter() http.Handler {
	r := bunrouter.New().Compat()
	r.CompatGroup.POST("/orders", ByHand)
	return r
}

// Chi serves ByHand with chi.
func Chi() http.Handler {
	r := chi.NewRouter()
	r.Post("/orders", ByHand)
	return r
}

// Echo does the work of ByHand.
func Echo() http.Handler {
	e := echo.New()
	e.POST("/orders", func(c *echo.Context) error {
		data, err := io.ReadAll(http.MaxBytesReader(c.Response(), c.Request().Body, maxBody))
		if err != nil {
			return c.NoContent(http.StatusBadRequest)
		}
		o, err := payload.Decode(data)
		if err != nil {
			return c.NoContent(http.StatusUnprocessableEntity)
		}
		return c.JSONBlob(http.StatusOK, payload.JSON(o))
	})
	return e
}

// GoflowInput is Goflow without the check of the output, which the others do
// not make either.
func GoflowInput() http.Handler {
	r := goflow.New(goflow.WithMaxBodyBytes(maxBody))
	r.POST("/orders", goflow.Procedure().Input(payload.Schema).
		Handler(func(_ *goflow.Context, in payload.Order) (payload.Order, error) { return in, nil }))
	if err := r.Finalize(); err != nil {
		log.Fatal(err)
	}
	return r
}

// Fiber does the work of ByHand.
func Fiber(immutable bool) *fiber.App {
	app := fiber.New(fiber.Config{Immutable: immutable, BodyLimit: maxBody})
	app.Post("/orders", func(c fiber.Ctx) error {
		o, err := payload.Decode(c.Body())
		if err != nil {
			return c.SendStatus(fiber.StatusUnprocessableEntity)
		}
		c.Set("Content-Type", "application/json")
		return c.Send(payload.JSON(o))
	})
	return app
}
