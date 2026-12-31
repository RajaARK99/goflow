// Command live sends messages to all connected browsers, with server-sent
// events and with a WebSocket. Open http://localhost:8080 in two windows.
package main

import (
	"embed"
	"io/fs"
	"log"
	"strconv"
	"sync"

	"github.com/RajaARK99/goflow"
	ws "github.com/RajaARK99/goflow/adapters/websocket"
	"github.com/RajaARK99/goflow/z"
)

//go:embed public
var public embed.FS

type Message struct {
	Text string `json:"text" z:"trim, min=1 'Say something', max=200"`
}

var MessageSchema = z.For[Message]()

// Room passes messages on to everybody who listens.
type Room struct {
	mu        sync.Mutex
	last      int
	listeners map[chan *goflow.Event[Message]]bool
}

func NewRoom() *Room { return &Room{listeners: map[chan *goflow.Event[Message]]bool{}} }

func (r *Room) Join() (messages chan *goflow.Event[Message], leave func()) {
	ch := make(chan *goflow.Event[Message], 16)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listeners[ch] = true
	return ch, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.listeners, ch)
	}
}

func (r *Room) Say(m Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last++
	ev := &goflow.Event[Message]{ID: strconv.Itoa(r.last), Data: m} // encoded once for all
	for ch := range r.listeners {
		select {
		case ch <- ev:
		default: // a listener that is too slow misses the message
		}
	}
}

func newAPI(room *Room) *goflow.Router {
	say := goflow.Procedure().
		Input(MessageSchema).
		Handler(func(_ *goflow.Context, in Message) (goflow.None, error) {
			room.Say(in)
			return goflow.None{}, nil
		})

	listen := goflow.Procedure().
		Events(MessageSchema).
		Stream(func(ctx *goflow.Context, _ goflow.None, out *goflow.Stream[Message]) error {
			messages, leave := room.Join()
			defer leave()
			if err := out.Open(); err != nil { // the first message may take a while
				return err
			}
			for {
				select {
				case <-ctx.Context().Done():
					return nil
				case ev := <-messages:
					if err := out.SendEvent(ev); err != nil {
						return err
					}
				}
			}
		})

	chat := ws.Handler(ws.Config{}, MessageSchema, MessageSchema,
		func(_ *goflow.Context, conn *ws.Conn[Message, Message]) error {
			messages, leave := room.Join()
			defer leave()
			go func() {
				for {
					select {
					case <-conn.Context().Done():
						return
					case ev := <-messages:
						if conn.Send(ev.Data) != nil {
							return
						}
					}
				}
			}()
			for {
				m, err := conn.Receive()
				if err != nil {
					return err
				}
				room.Say(m)
			}
		})

	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{Path: "/openapi.json", Title: "Live", Version: "1.0.0"}))
	api.POST("/messages", say)
	api.GET("/messages", listen)
	api.GET("/chat", chat, goflow.Hidden())
	files, _ := fs.Sub(public, "public")
	api.Static("/", files, goflow.StaticOptions{})
	return api
}

func main() {
	if err := newAPI(NewRoom()).Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
