// Package goflow is a server-side HTTP API framework built on net/http.
//
// A [Router] is an [http.Handler]. Register routes on it, call
// [Router.Finalize] to compile and check them, and serve it:
//
//	api := goflow.New()
//	api.GET("/health", func(ctx *goflow.Context) error {
//		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
//	})
//	if err := api.Finalize(); err != nil {
//		log.Fatal(err)
//	}
//	log.Fatal(http.ListenAndServe(":8080", api))
//
// A procedure adds typed input and output with schemas of the package z:
//
//	getUser := goflow.Procedure().
//		Input(GetUserSchema).
//		Output(UserSchema).
//		Handler(func(ctx *goflow.Context, in GetUser) (User, error) { ... })
//	api.GET("/users/:id", getUser)
//
// Handlers return errors. An [Error] becomes an RFC 9457 problem response;
// any other error becomes a generic 500 and is only logged.
//
// Goflow needs the encoding/json/v2 packages, so it does not build with
// GOEXPERIMENT=nojsonv2.
package goflow
