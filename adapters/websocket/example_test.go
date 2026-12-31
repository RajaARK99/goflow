package ws_test

import (
	"fmt"

	"github.com/RajaARK99/goflow"
	ws "github.com/RajaARK99/goflow/adapters/websocket"
	"github.com/RajaARK99/goflow/z"
)

func ExampleHandler() {
	type Message struct {
		Text string `json:"text"`
	}
	schema := z.For[Message]()
	echo := ws.Handler(ws.Config{}, schema, schema,
		func(ctx *goflow.Context, conn *ws.Conn[Message, Message]) error {
			for {
				message, err := conn.Receive()
				if err != nil {
					return err
				}
				if err := conn.Send(message); err != nil {
					return err
				}
			}
		})

	api := goflow.New()
	api.GET("/echo", echo, goflow.Hidden())
	fmt.Println(api.Finalize())
	// Output: <nil>
}
