package main

import (
	"io"
	"net"
	"syscall"
	"testing"
	"time"
)

func TestDial(t *testing.T) {
	// Define a test server.
	listener, err := net.Listen("tcp", "127.0.0.1:")
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})

	// Start server on seperate virtual thread.
	go func() {
		defer func() { done <- struct{}{} }()

		// Continously accept connection requests.
		for {

			// Accepts a new connection.
			conn, err := listener.Accept()
			if err != nil {
				t.Log(err)
				return
			}

			// Create new virtual thread to handle this new connection.
			go func(c net.Conn) {
				// Ensure to close, also tell main thread that we are closing the connection.
				defer func() {
					c.Close()
					done <- struct{}{}
				}()

				// Create an application layer buffer for bytes. TCP has no concept of packets.
				buf := make([]byte, 1024)

				for {

					// Retrieve bytes of packets from application layer buffer.
					n, err := c.Read(buf)
					if err != nil {
						if err != io.EOF {
							t.Error(err)
						}

						// Told to end function, return also allow deferred methods (close) to run.
						return
					}

					t.Logf("received: %q", buf[:n])
				}
			}(conn)

		}
	}()

	// Create a connection with the listener.
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	conn.Close()
	// <- is the 'receive' operator.
	// Blocks until we receives a message on the done channel.
	<-done

	listener.Close()
	// Wait for a done message.
	<-done
}

// The net.DialTimeout function does not expose the net.Dialer.
// Create Mock that overrides the Control function to return an error to simulate DNS time-out error.
func DialTimeout(network, address string, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{
		// Override Control function.
		Control: func(_, addr string, _ syscall.RawConn) error {
			// Cause to return an error
			return &net.DNSError{
				Err:         "connection timed out",
				Name:        addr,
				Server:      "127.0.0.1",
				IsTimeout:   true,
				IsTemporary: true,
			}
		},
		Timeout: timeout,
	}
	return d.Dial(network, address)
}
