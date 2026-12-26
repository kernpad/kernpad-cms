//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd

package main

import "net"

func listenAddr(addr string, reuse bool) (net.Listener, error) {
	return net.Listen("tcp", addr)
}
