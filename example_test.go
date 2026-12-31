package goflow_test

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

func Example() {
	errUserNotFound := goflow.NewError(http.StatusNotFound, "user_not_found", "User not found")

	api := goflow.New(quiet())
	users := api.Group("/users")
	users.GET("/:id", func(ctx *goflow.Context) error {
		if ctx.Param("id") != "7" {
			return errUserNotFound
		}
		return ctx.JSON(http.StatusOK, map[string]string{"id": "7", "name": "Ada"})
	})
	if err := api.Finalize(); err != nil {
		panic(err)
	}

	for _, path := range []string{"/users/7", "/users/8"} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		fmt.Println(w.Code, w.Body)
	}
	// Output:
	// 200 {"id":"7","name":"Ada"}
	// 404 {"title":"Not Found","status":404,"detail":"User not found","code":"user_not_found"}
}

func ExampleRouter_Run() {
	api := goflow.New()
	api.GET("/health", func(ctx *goflow.Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})
	// Checks all routes and schemas, serves, and stops cleanly on Ctrl+C.
	if err := api.Run(":8080"); err != nil {
		log.Fatal(err)
	}
}

func ExampleRouter_Finalize() {
	api := goflow.New()
	ok := func(ctx *goflow.Context) error { return ctx.NoContent() }
	api.GET("/users/:id", ok)
	api.GET("/users/:name", ok)

	// In a test, this finds mistakes without starting a server.
	fmt.Println(api.Finalize() != nil)
	// Output: true
}

func ExampleProcedureBuilder_Check() {
	type note struct {
		ID int64 `json:"id"`
	}
	errNotYours := goflow.NewError(http.StatusForbidden, "not_yours", "This note belongs to somebody else")

	api := goflow.New(quiet())
	api.GET("/notes/:id", goflow.Procedure().
		Input(z.For[note]()).
		Check(func(ctx *goflow.Context, in note) error {
			if in.ID != 1 {
				return errNotYours
			}
			return nil
		}).
		Handler(func(ctx *goflow.Context, in note) (note, error) { return in, nil }))

	for _, path := range []string{"/notes/1", "/notes/2"} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		fmt.Println(w.Code)
	}
	// Output:
	// 200
	// 403
}

func ExampleProcedureBuilder_Responses() {
	type report struct {
		Text string `json:"text"`
	}
	type job struct {
		Progress int `json:"progress"`
	}
	api := goflow.New(quiet())
	api.GET("/report", goflow.Procedure().
		Responses(
			goflow.On[report](http.StatusOK, z.For[report]()),
			goflow.On[job](http.StatusAccepted, z.For[job]()),
		).
		Handler(func(ctx *goflow.Context, _ goflow.None) (any, error) {
			return job{Progress: 50}, nil // the type selects the response
		}))

	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest("GET", "/report", nil))
	fmt.Println(w.Code, w.Body)
	// Output: 202 {"progress":50}
}

func ExampleProcedureBuilder_Stream() {
	type tick struct {
		N int `json:"n"`
	}
	api := goflow.New(quiet())
	api.GET("/ticks", goflow.Procedure().
		Events(z.For[tick]()).
		Stream(func(ctx *goflow.Context, _ goflow.None, out *goflow.Stream[tick]) error {
			for n := range 2 {
				if err := out.Send(tick{n}); err != nil {
					return err
				}
			}
			return nil
		}))

	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest("GET", "/ticks", nil))
	fmt.Print(w.Body)
	// Output:
	// data: {"n":0}
	//
	// data: {"n":1}
}

func ExampleMultipart() {
	const maxAvatar = 5 << 20
	type avatar struct {
		UserID int64       `json:"userId"`
		File   goflow.File `json:"file"`
	}
	upload := goflow.Procedure().
		Input(z.For(func(in *avatar, r *z.Rules) {
			r.Field(&in.File, z.File().Max(maxAvatar).Types("image/png", "image/jpeg"))
		}), goflow.Multipart()).
		Handler(func(ctx *goflow.Context, in avatar) (goflow.None, error) {
			return goflow.None{}, in.File.SaveTo(fmt.Sprintf("avatars/%d", in.UserID))
		})

	api := goflow.New()
	api.POST("/users/:userId/avatar", upload)
	fmt.Println(api.Finalize())
	// Output: <nil>
}

func ExampleWithErrorMapper() {
	errNoRows := errors.New("no rows")
	errNotFound := goflow.NewError(http.StatusNotFound, "not_found", "There is no such thing")

	api := goflow.New(quiet(), goflow.WithErrorMapper(func(err error) *goflow.Error {
		if errors.Is(err, errNoRows) {
			return errNotFound
		}
		return nil // the usual rules
	}))
	api.GET("/", func(ctx *goflow.Context) error { return fmt.Errorf("load: %w", errNoRows) })

	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	fmt.Println(w.Code)
	// Output: 404
}
