package conn

import (
	"crypto/rand"
	"io"
	"net"
	"testing"
)

func TestReadIntoBuffer(t *testing.T) {
	// Server side data.
	payload := make([]byte, 1<<24) // 16MB

	// Read a random value and place into payload.
	_, err := rand.Read(payload)
	if err != nil {
		t.Fatal(err)
	}

	// Initialise a listener, let OS provide an available port on local machine.
	listener, err := net.Listen("tcp", "127.0.0.1:")
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		// Start listener on seperate goroutine, blocks until it accepts a connection.
		conn, err := listener.Accept()
		if err != nil {
			t.Log(err)
			return
		}
		defer conn.Close()

		// Return the payload back to client using the connection.
		_, err = conn.Write(payload)
		if err != nil {
			t.Error(err)
		}
	}()

	// Start a connection object on the client side.
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	// Client side data. Notice how it is smaller than what the server will send us.
	buf := make([]byte, 1<<19) // 512KB

	for {
		// Read the provided payload from the connection.
		n, err := conn.Read(buf)
		if err != nil {
			if err != io.EOF {
				t.Error(err)
			}
			break
		}
		t.Logf("read %d bytes", n) // buf[:n] is the data read from conn
	}
	conn.Close()
}
