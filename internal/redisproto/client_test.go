package redisproto

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestClientCommands(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	store := map[string]string{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				bw := bufio.NewWriter(c)
				for {
					args, err := readArray(br)
					if err != nil {
						return
					}
					if len(args) == 0 {
						continue
					}
					switch strings.ToUpper(args[0]) {
					case "AUTH":
						fmt.Fprint(bw, "+OK\r\n")
					case "SELECT":
						fmt.Fprint(bw, "+OK\r\n")
					case "PING":
						fmt.Fprint(bw, "+PONG\r\n")
					case "SET":
						store[args[1]] = args[2]
						fmt.Fprint(bw, "+OK\r\n")
					case "GET":
						if v, ok := store[args[1]]; ok {
							fmt.Fprintf(bw, "$%d\r\n%s\r\n", len(v), v)
						} else {
							fmt.Fprint(bw, "$-1\r\n")
						}
					case "DEL":
						delete(store, args[1])
						fmt.Fprint(bw, ":1\r\n")
					case "PUBLISH":
						fmt.Fprint(bw, ":1\r\n")
					default:
						fmt.Fprint(bw, "+OK\r\n")
					}
					bw.Flush()
				}
			}(conn)
		}
	}()
	c, err := New(Config{Addr: ln.Addr().String(), Password: "pw", DB: 2, Prefix: "kp", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Ping(); err != nil {
		t.Fatal(err)
	}
	if err := c.Set("a", "hello", time.Minute); err != nil {
		t.Fatal(err)
	}
	v, ok, err := c.Get("a")
	if err != nil || !ok || v != "hello" {
		t.Fatalf("get = %q %v %v", v, ok, err)
	}
	if _, ok, err := c.Get("missing"); err != nil || ok {
		t.Fatalf("missing get = %v %v", ok, err)
	}
	if err := c.Publish("invalidate", "1"); err != nil {
		t.Fatal(err)
	}
}

func readArray(br *bufio.Reader) ([]string, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || line[0] != '*' {
		return nil, fmt.Errorf("bad array %q", line)
	}
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(line[1:]), "%d", &n); err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		hdr, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		var l int
		if _, err := fmt.Sscanf(strings.TrimSpace(hdr[1:]), "%d", &l); err != nil {
			return nil, err
		}
		buf := make([]byte, l+2)
		if _, err := br.Read(buf); err != nil {
			return nil, err
		}
		out = append(out, string(buf[:l]))
	}
	return out, nil
}
