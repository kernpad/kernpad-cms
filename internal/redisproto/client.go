// Package redisproto implements a tiny RESP2 Redis client used for optional
// distributed page cache and cache invalidation. It intentionally supports
// only the commands Kernpad needs so no third-party dependency is required.
package redisproto

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Addr          string
	Password      string
	DB            int
	TLS           bool
	Prefix        string
	Timeout       time.Duration
	Mode          string // single | sentinel | cluster
	MasterName    string
	SentinelAddrs []string
}

type Client struct {
	cfg  Config
	mu   sync.Mutex
	conn net.Conn
	br   *bufio.Reader
	pw   *bufio.Writer
}

func New(cfg Config) (*Client, error) {
	if cfg.Mode == "" {
		cfg.Mode = "single"
	}
	if cfg.Mode == "sentinel" && (strings.TrimSpace(cfg.MasterName) == "" || len(cfg.SentinelAddrs) == 0) {
		return nil, errors.New("redis sentinel requires master name and sentinel address")
	}
	if cfg.Mode == "cluster" && strings.TrimSpace(cfg.Addr) == "" {
		return nil, errors.New("redis cluster requires a seed address")
	}
	if strings.TrimSpace(cfg.Addr) == "" && cfg.Mode != "sentinel" {
		return nil, errors.New("redis address is empty")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 3 * time.Second
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "kernpad"
	}
	c := &Client{cfg: cfg}
	if err := c.connect(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) cfgConn() (net.Conn, error) {
	return dialAddr(c.cfg.Addr, c.cfg)
}

func dialAddr(addr string, cfg Config) (net.Conn, error) {
	d := net.Dialer{Timeout: cfg.Timeout}
	if cfg.TLS {
		return tls.DialWithDialer(&d, "tcp", addr, &tls.Config{MinVersion: tls.VersionTLS12})
	}
	return d.Dial("tcp", addr)
}

// resolveSentinel asks any configured sentinel for the current master address.
func resolveSentinel(cfg Config) (string, error) {
	var lastErr error
	for _, addr := range cfg.SentinelAddrs {
		addr = strings.TrimSpace(addr)
		if addr == "" {
			continue
		}
		conn, err := dialAddr(addr, cfg)
		if err != nil {
			lastErr = err
			continue
		}
		br := bufio.NewReader(conn)
		bw := bufio.NewWriter(conn)
		if cfg.Password != "" {
			if err := writeCommand(bw, "AUTH", cfg.Password); err != nil {
				conn.Close()
				lastErr = err
				continue
			}
			if _, err := readReply(br); err != nil {
				conn.Close()
				lastErr = err
				continue
			}
		}
		_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
		if err := writeCommand(bw, "SENTINEL", "get-master-addr-by-name", cfg.MasterName); err != nil {
			conn.Close()
			lastErr = err
			continue
		}
		rep, err := readReply(br)
		conn.Close()
		if err != nil {
			lastErr = err
			continue
		}
		arr, ok := rep.([]any)
		if !ok || len(arr) < 2 {
			lastErr = errors.New("invalid sentinel master reply")
			continue
		}
		host, _ := arr[0].(string)
		port, _ := arr[1].(string)
		if host == "" || port == "" {
			lastErr = errors.New("sentinel returned empty master address")
			continue
		}
		return net.JoinHostPort(host, port), nil
	}
	if lastErr == nil {
		lastErr = errors.New("no redis sentinel address configured")
	}
	return "", lastErr
}

func (c *Client) connect() error {
	if c.cfg.Mode == "sentinel" {
		addr, err := resolveSentinel(c.cfg)
		if err != nil {
			return err
		}
		c.cfg.Addr = addr
	}
	conn, err := c.cfgConn()
	if err != nil {
		return err
	}
	br := bufio.NewReader(conn)
	bw := bufio.NewWriter(conn)
	if c.cfg.Password != "" {
		if err := writeCommand(bw, "AUTH", c.cfg.Password); err != nil {
			conn.Close()
			return err
		}
		if _, err := readReply(br); err != nil {
			conn.Close()
			return err
		}
	}
	if c.cfg.DB > 0 {
		if err := writeCommand(bw, "SELECT", strconv.Itoa(c.cfg.DB)); err != nil {
			conn.Close()
			return err
		}
		if _, err := readReply(br); err != nil {
			conn.Close()
			return err
		}
	}
	c.conn, c.br, c.pw = conn, br, bw
	return nil
}

func (c *Client) ensure() error {
	if c.conn != nil {
		return nil
	}
	return c.connect()
}

func (c *Client) reset() {
	if c.conn != nil {
		_ = c.conn.Close()
	}
	c.conn, c.br, c.pw = nil, nil, nil
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn, c.br, c.pw = nil, nil, nil
	return err
}

func (c *Client) Prefix() string { return c.cfg.Prefix }

func (c *Client) doWithRetry(args ...string) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ask := false
	for attempt := 0; attempt < 6; attempt++ {
		if err := c.ensure(); err != nil {
			return nil, err
		}
		_ = c.conn.SetDeadline(time.Now().Add(c.cfg.Timeout))
		if ask {
			if err := writeCommand(c.pw, "ASKING"); err != nil {
				c.reset()
				ask = false
				continue
			}
			if _, err := readReply(c.br); err != nil {
				c.reset()
				ask = false
				continue
			}
			ask = false
		}
		if err := writeCommand(c.pw, args...); err != nil {
			c.reset()
			continue
		}
		rep, err := readReply(c.br)
		if err != nil {
			// Redis Cluster redirects arrive as RESP errors.
			if c.cfg.Mode == "cluster" || strings.Contains(err.Error(), "MOVED ") || strings.Contains(err.Error(), "ASK ") {
				if host, askRedirect, ok := parseRedirect(err.Error()); ok {
					c.cfg.Addr = host
					c.reset()
					ask = askRedirect
					continue
				}
			}
			c.reset()
			continue
		}
		return rep, nil
	}
	return nil, errors.New("redis command failed")
}

// parseRedirect extracts host:port from "MOVED 1234 host:port" or
// "ASK 1234 host:port".
func parseRedirect(msg string) (string, bool, bool) {
	fields := strings.Fields(msg)
	if len(fields) < 3 {
		return "", false, false
	}
	if fields[0] != "MOVED" && fields[0] != "ASK" {
		return "", false, false
	}
	return fields[2], fields[0] == "ASK", true
}

func (c *Client) Ping() error {
	rep, err := c.doWithRetry("PING")
	if err != nil {
		return err
	}
	s, _ := rep.(string)
	if !strings.EqualFold(s, "PONG") {
		return fmt.Errorf("unexpected PING reply: %v", rep)
	}
	return nil
}

func (c *Client) Get(key string) (string, bool, error) {
	rep, err := c.doWithRetry("GET", c.cfg.Prefix+":"+key)
	if err != nil {
		return "", false, err
	}
	if rep == nil {
		return "", false, nil
	}
	s, ok := rep.(string)
	if !ok {
		return "", false, fmt.Errorf("unexpected GET reply")
	}
	return s, true, nil
}

func (c *Client) Set(key, value string, ttl time.Duration) error {
	args := []string{"SET", c.cfg.Prefix + ":" + key, value}
	if ttl > 0 {
		args = append(args, "PX", strconv.FormatInt(ttl.Milliseconds(), 10))
	}
	rep, err := c.doWithRetry(args...)
	if err != nil {
		return err
	}
	if s, _ := rep.(string); !strings.EqualFold(s, "OK") {
		return fmt.Errorf("unexpected SET reply: %v", rep)
	}
	return nil
}

func (c *Client) Del(keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	args := []string{"DEL"}
	for _, k := range keys {
		args = append(args, c.cfg.Prefix+":"+k)
	}
	_, err := c.doWithRetry(args...)
	return err
}

func (c *Client) Publish(channel, message string) error {
	_, err := c.doWithRetry("PUBLISH", c.cfg.Prefix+":"+channel, message)
	return err
}

// Subscribe listens for messages on channel until ctx is cancelled or the
// connection fails. The callback runs synchronously on the listen goroutine.
func (c *Client) Subscribe(ctx context.Context, channel string, fn func(string)) error {
	if c.cfg.Mode == "sentinel" {
		if addr, err := resolveSentinel(c.cfg); err == nil {
			c.cfg.Addr = addr
		}
	}
	conn, err := c.cfgConn()
	if err != nil {
		return err
	}
	defer conn.Close()
	br := bufio.NewReader(conn)
	bw := bufio.NewWriter(conn)
	if c.cfg.Password != "" {
		if err := writeCommand(bw, "AUTH", c.cfg.Password); err != nil {
			return err
		}
		if _, err := readReply(br); err != nil {
			return err
		}
	}
	if c.cfg.DB > 0 {
		if err := writeCommand(bw, "SELECT", strconv.Itoa(c.cfg.DB)); err != nil {
			return err
		}
		if _, err := readReply(br); err != nil {
			return err
		}
	}
	if err := writeCommand(bw, "SUBSCRIBE", c.cfg.Prefix+":"+channel); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	defer close(done)
	for {
		rep, err := readReply(br)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		arr, ok := rep.([]any)
		if !ok || len(arr) < 3 {
			continue
		}
		kind, _ := arr[0].(string)
		_ = kind
		if len(arr) == 3 {
			payload, _ := arr[2].(string)
			fn(payload)
		}
	}
}

func writeCommand(w *bufio.Writer, args ...string) error {
	if _, err := fmt.Fprintf(w, "*%d\r\n", len(args)); err != nil {
		return err
	}
	for _, a := range args {
		if _, err := fmt.Fprintf(w, "$%d\r\n%s\r\n", len(a), a); err != nil {
			return err
		}
	}
	return w.Flush()
}

func readReply(r *bufio.Reader) (any, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || line[len(line)-2] != '\r' {
		return nil, errors.New("invalid RESP line")
	}
	prefix := line[0]
	body := strings.TrimSuffix(line[1:], "\r\n")
	switch prefix {
	case '+':
		return body, nil
	case '-':
		return nil, errors.New(body)
	case ':':
		n, err := strconv.ParseInt(body, 10, 64)
		return n, err
	case '$':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		if buf[n] != '\r' || buf[n+1] != '\n' {
			return nil, errors.New("invalid RESP bulk terminator")
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			v, err := readReply(r)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unknown RESP prefix %q", prefix)
	}
}
