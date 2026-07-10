package main

import (
	"net"
	"testing"
)

func TestProxyListeningTrueWhenSomethingListens(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if !ProxyListening(port) {
		t.Fatalf("expected listening on %d", port)
	}
}

func TestProxyListeningFalseWhenNothingListens(t *testing.T) {
	// Grab a port then immediately release it so nothing is listening.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if ProxyListening(port) {
		t.Fatalf("expected nothing listening on %d", port)
	}
}
