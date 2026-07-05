package main

import (
	"context"
	"io"
	"net"
	"sync"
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

func TestDialTimeout(t *testing.T) {
	// Ensuring that a connection does not block a thread and instead opts to timeout if taking too long.
	conn, err := DialTimeout("tcp", "10.0.0.1:http", 5*time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("connection did not time out")
	}

	// Assert that the error was a network error (not some config error).
	nErr, ok := err.(net.Error)
	if !ok {
		t.Fatal(err)
	}

	if !nErr.Timeout() {
		t.Fatal("error is not a timeout")
	}
}

// Alternative DialTimeout utilising a context object with a deadline.
func TestDialContext(t *testing.T) {
	// How much time the context is allowed to take to create a connection.
	dl := time.Now().Add(5 * time.Nanosecond)

	// Create the context object passing the deadline time.
	ctx, cancel := context.WithDeadline(context.Background(), dl)
	defer cancel()

	// Create Dialer object.
	var d net.Dialer

	// Override dialers Control function to do nothing but sleep, forcing connection to miss the deadline.
	d.Control = func(_, _ string, _ syscall.RawConn) error {
		// Sleep long enough to reach context deadline
		time.Sleep(5*time.Nanosecond + time.Nanosecond)
		return nil
	}

	// Attempt to create a connection ensuring to pass the created context.
	conn, err := d.DialContext(ctx, "tcp", "10.0.0.0:80")

	if err == nil {
		// The context failed to cancel the connection.
		conn.Close()
		t.Fatal("connection did not timeout")
	}

	// Ensure error indeed was a network error, specificically a timeout error.
	nErr, ok := err.(net.Error)
	if !ok {
		t.Error(err)
	} else {
		if !nErr.Timeout() {
			t.Errorf("error was not a timeout: %v", err)
		}
	}

	// We expect the context.DeadlineExceeded error only.
	if ctx.Err() != context.DeadlineExceeded {
		t.Errorf("error is not a timeout")
	}
}

// A context can be cancelled manually (no need for a deadline).
func TestDialContextCancel(t *testing.T) {
	// Cancellable context no deadline needed.
	ctx, cancel := context.WithCancel(context.Background())
	sync := make(chan struct{})

	// Create goroutine to attempt to form a connection, we will the context immediatley after.
	go func() {
		defer func() { sync <- struct{}{} }()

		var d net.Dialer
		d.Control = func(_, _ string, _ syscall.RawConn) error {
			time.Sleep(time.Second)
			return nil
		}
		conn, err := d.DialContext(ctx, "tcp", "10.0.0.1:80")
		if err != nil {
			t.Log(err)
			return
		}
		conn.Close()
		t.Error("connection did not time out")
	}()

	// Call cancel immediately.
	cancel()
	<-sync

	if ctx.Err() != context.Canceled {
		t.Errorf("expected cancelled context; actual: %q", ctx.Err())
	}
}

func TestDialContextCancelFanOut(t *testing.T) {
	// Creating a single context, intended to be shared by many dialers.
	ctx, cancel := context.WithDeadline(
		context.Background(),
		time.Now().Add(10*time.Second),
	)

	// Listener to point many dialers to.
	listener, err := net.Listen("tcp", "127.0.0.1:")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	// Only accepting a single connection on this listener.
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			conn.Close()
		}
	}()

	dial := func(ctx context.Context, address string, response chan int, id int, wg *sync.WaitGroup) {
		defer wg.Done()

		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", address)
		if err != nil {
			return
		}
		c.Close()

		// Either cancelled or get response.
		select {
		case <-ctx.Done():
		case response <- id:
		}
	}

	res := make(chan int)
	var wg sync.WaitGroup

	// Spawn many diallers sharing the same context.
	for i := range 10 {
		wg.Add(1)
		go dial(ctx, listener.Addr().String(), res, i+1, &wg)
	}

	// Once one of the dialers receives a repsonse.
	response := <-res

	// Cancel immediately.
	cancel()

	// Wait for all dialers to acknowledge cancelled context and return.
	wg.Wait()
	close(res)

	// Expect specifically Cancelled context, e.g. NOT DeadlineExceeded
	if ctx.Err() != context.Canceled {
		t.Errorf("expected cancelled context; actual: %s", ctx.Err())
	}

	t.Logf("dialer %d retrieved the resource", response)
}

// Deadlines for Read and Write events.
// Used to provide client time to send data, on each new data send, the deadline is pushed further allocating
// more time for the seemingly active client.
func TestDeadline(t *testing.T) {
	sync := make(chan struct{})

	// Test listener for the connection to establish with.
	listener, err := net.Listen("tcp", "127.0.0.1:")
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		// Accepts a single connection.
		conn, err := listener.Accept()
		if err != nil {
			t.Log(err)
			return
		}
		defer func() {
			conn.Close()
			close(sync)
		}()

		// A deadline is assigned to the connection to ensure it does not unintentionally live forever.
		err = conn.SetDeadline(time.Now().Add(5 * time.Second))
		if err != nil {
			t.Error(err)
			return
		}

		// Read a message.
		buf := make([]byte, 1)
		_, err = conn.Read(buf) // Blocked until remote node sends data.
		nErr, ok := err.(net.Error)
		if !ok || !nErr.Timeout() {
			t.Errorf("expected timeout error; actual: %v", err)
		}

		sync <- struct{}{}

		// Received a message so extend the deadline.
		err = conn.SetDeadline(time.Now().Add(5 * time.Second))
		if err != nil {
			t.Error(err)
			return
		}

		_, err = conn.Read(buf)
		if err != nil {
			t.Error(err)
		}
	}()

	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	<-sync

	_, err = conn.Write([]byte("1"))
	if err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	if err != io.EOF {
		t.Errorf("expected server termination; actual: %v", err)
	}
}
