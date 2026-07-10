package main

import (
	"fmt"
	"net"
	"time"
)

// ProxyListening reports whether something accepts TCP on 127.0.0.1:port.
func ProxyListening(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 500*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
