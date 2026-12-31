// Package soak looks for problems that short tests do not show, such as memory
// that grows slowly. The server under test runs as another process, so that
// what it needs can be told from what the clients need.
package soak

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Serve runs the server under test until it is asked to stop.
func Serve() error { return newServer().Run(address) }

// Mix sends many kinds of requests for some time, and reports whether every
// answer was right and the server did not grow.
func Mix(serverArgs []string, duration time.Duration, workers int) error {
	server, err := start(serverArgs)
	if err != nil {
		return err
	}
	ok := mix(duration, workers)
	asked := time.Now()
	_ = server.Process.Signal(syscall.SIGTERM)
	err = server.Wait()
	fmt.Printf("server stopped after %v: %v\n", time.Since(asked).Round(time.Millisecond), err)
	return result(ok, err)
}

// Live opens many streams at the same time, and reports whether every event
// arrived and all streams ended properly when the server was asked to stop.
func Live(serverArgs []string, conns int) error {
	server, err := start(serverArgs)
	if err != nil {
		return err
	}
	ok := live(conns, server) // asks the server to stop; a second signal would kill it
	return result(ok, server.Wait())
}

func result(ok bool, err error) error {
	if !ok {
		err = errors.Join(errors.New("the results are not good"), err)
	}
	return err
}

// start runs this program again as the server.
func start(args []string) (*exec.Cmd, error) {
	if c, err := net.Dial("tcp", address); err == nil {
		c.Close()
		return nil, fmt.Errorf("something else uses %s", address)
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	server := exec.Command(self, args...)
	server.Stderr = os.Stderr
	if err := server.Start(); err != nil {
		return nil, err
	}
	for range startAttempts {
		if c, err := net.Dial("tcp", address); err == nil {
			c.Close()
			return server, nil
		}
		time.Sleep(startPause)
	}
	log.Print("stopping a server that does not answer")
	return nil, errors.Join(errors.New("the server does not answer"), server.Process.Kill())
}
