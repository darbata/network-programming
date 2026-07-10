package main

import (
	"net"
	"testing"
)

func TestListener(t *testing.T) {
	// Start a server listening.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	// Remember to close the listener once done with it.
	defer func() { _ = listener.Close() }()

	t.Logf("bound to %q", listener.Addr())
}
