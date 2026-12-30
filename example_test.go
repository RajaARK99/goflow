package goflow_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/RajaARK99/goflow"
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
