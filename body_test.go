package goflow_test

import (
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
)

func TestBODY1_SlowClients(t *testing.T) {
	r := newRouter(goflow.WithBodyTimeout(300 * time.Millisecond))
	r.POST("/b", func(c *goflow.Context) error {
		b, err := c.Body()
		if err != nil {
			return err
		}
		time.Sleep(400 * time.Millisecond) // the time of the handler does not count
		if c.Context().Err() != nil {
			t.Error("the context ended")
		}
		return c.Text(200, fmt.Sprint(len(b)))
	})
	s := httptest.NewServer(r)
	defer s.Close()
	conn, err := net.Dial("tcp", s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	reply := make([]byte, 4096)
	for range 2 { // the connection stays usable after a body in time
		io.WriteString(conn, "POST /b HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\nab")
		if n, err := conn.Read(reply); err != nil || !strings.HasPrefix(string(reply[:n]), "HTTP/1.1 200") {
			t.Fatalf("%q, %v", reply[:n], err)
		}
	}
	start := time.Now()
	io.WriteString(conn, "POST /b HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\na")
	if n, _ := conn.Read(reply); !strings.HasPrefix(string(reply[:n]), "HTTP/1.1 408") || time.Since(start) > 5*time.Second {
		t.Errorf("%q after %v", reply[:n], time.Since(start))
	}
}
