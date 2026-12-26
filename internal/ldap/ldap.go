// Package ldap implements the minimal LDAP v3 bind/search subset needed for
// enterprise directory login without pulling in third-party dependencies.
package ldap

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	URL          string
	BaseDN       string
	BindDN       string
	BindPassword string
	UserFilter   string
	AttrEmail    string
	AttrName     string
	AttrLogin    string
	Timeout      time.Duration
	InsecureTLS  bool
}

type User struct {
	DN          string
	Username    string
	Email       string
	DisplayName string
}

// Authenticate looks up username in the directory, then verifies the password
// by a simple bind as the found user DN. An empty password is rejected because
// many servers treat it as an anonymous bind success.
func Authenticate(ctx context.Context, cfg Config, username, password string) (*User, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, errors.New("ldap: empty username or password")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	addr, useTLS, err := parseURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: cfg.Timeout}
	var conn net.Conn
	if useTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{InsecureSkipVerify: cfg.InsecureTLS, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
	}
	cl := &client{conn: conn, br: bufio.NewReader(conn), nextID: 1}
	if cfg.BindDN != "" {
		if err := cl.bind(1, cfg.BindDN, cfg.BindPassword); err != nil {
			return nil, fmt.Errorf("ldap service bind: %w", err)
		}
	}
	filter := cfg.UserFilter
	if filter == "" {
		filter = "(|(uid={username})(mail={username})(sAMAccountName={username}))"
	}
	filter = strings.ReplaceAll(filter, "{username}", escapeFilter(username))
	entries, err := cl.search(cfg.BaseDN, filter)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("ldap: user not found")
	}
	e := entries[0]
	// Verify credentials with a fresh connection bound as the user.
	if err := verifyBind(ctx, addr, useTLS, cfg, e.dn, password); err != nil {
		return nil, err
	}
	get := func(attrs []string, def string) string {
		for _, a := range attrs {
			if v := e.attrs[a]; len(v) > 0 && v[0] != "" {
				return v[0]
			}
		}
		return def
	}
	u := &User{
		DN:          e.dn,
		Username:    get([]string{cfg.AttrLogin, "uid", "sAMAccountName", "cn"}, username),
		Email:       get([]string{cfg.AttrEmail, "mail"}, ""),
		DisplayName: get([]string{cfg.AttrName, "displayName", "cn"}, username),
	}
	if u.Email == "" && strings.Contains(username, "@") {
		u.Email = username
	}
	return u, nil
}

func verifyBind(ctx context.Context, addr string, useTLS bool, cfg Config, dn, password string) error {
	dialer := &net.Dialer{Timeout: cfg.Timeout}
	var conn net.Conn
	var err error
	if useTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{InsecureSkipVerify: cfg.InsecureTLS, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
	cl := &client{conn: conn, br: bufio.NewReader(conn), nextID: 1}
	if err := cl.bind(1, dn, password); err != nil {
		return errors.New("ldap: invalid credentials")
	}
	return nil
}

func parseURL(raw string) (addr string, useTLS bool, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false, errors.New("ldap: empty url")
	}
	if !strings.Contains(raw, "://") {
		raw = "ldap://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false, err
	}
	switch u.Scheme {
	case "ldap":
		useTLS = false
	case "ldaps":
		useTLS = true
	default:
		return "", false, fmt.Errorf("ldap: unsupported scheme %q", u.Scheme)
	}
	addr = u.Host
	if !strings.Contains(addr, ":") {
		if useTLS {
			addr += ":636"
		} else {
			addr += ":389"
		}
	}
	return addr, useTLS, nil
}

// escapeFilter escapes a value for use inside an LDAP search filter (RFC 4515).
func escapeFilter(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', ')', '*', '\\', 0:
			fmt.Fprintf(&b, "\\%02x", s[i])
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

type client struct {
	conn   net.Conn
	br     *bufio.Reader
	nextID int
}

func (c *client) bind(id int, dn, password string) error {
	// BindRequest ::= [APPLICATION 0] SEQUENCE {
	//   version INTEGER, name OCTET STRING, authentication [0] simple }
	body := append(tlv(0x02, []byte{0x03}), tlv(0x04, []byte(dn))...)
	body = append(body, tlv(0x80, []byte(password))...)
	if err := c.send(id, 0x60, body); err != nil {
		return err
	}
	for {
		mid, op, val, err := c.readMessage()
		if err != nil {
			return err
		}
		if mid != id {
			continue
		}
		if op != 0x61 {
			return fmt.Errorf("ldap: unexpected bind response tag 0x%x", op)
		}
		code, _, msg, err := parseResult(val)
		if err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("ldap: bind failed (%d): %s", code, msg)
		}
		return nil
	}
}

type entry struct {
	dn    string
	attrs map[string][]string
}

func (c *client) search(baseDN, filter string) ([]entry, error) {
	id := 3
	var body []byte
	body = append(body, tlv(0x04, []byte(baseDN))...)
	body = append(body, tlv(0x0a, []byte{0x02})...)       // wholeSubtree
	body = append(body, tlv(0x0a, []byte{0x00})...)       // neverDerefAliases
	body = append(body, tlv(0x02, []byte{0x00, 0x64})...) // sizeLimit 100
	body = append(body, tlv(0x02, []byte{0x00, 0x0a})...) // timeLimit 10
	body = append(body, tlv(0x01, []byte{0x00})...)       // typesOnly false
	fb, err := encodeFilter(filter)
	if err != nil {
		return nil, err
	}
	body = append(body, fb...)
	// Return all user attributes (empty attribute list means all user attrs in
	// practice for common servers).
	body = append(body, tlv(0x30, nil)...)
	if err := c.send(id, 0x63, body); err != nil {
		return nil, err
	}
	var out []entry
	for {
		mid, op, val, err := c.readMessage()
		if err != nil {
			return nil, err
		}
		if mid != id {
			continue
		}
		switch op {
		case 0x64:
			e, err := parseSearchEntry(val)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		case 0x65:
			code, _, msg, err := parseResult(val)
			if err != nil {
				return nil, err
			}
			if code != 0 {
				return nil, fmt.Errorf("ldap: search failed (%d): %s", code, msg)
			}
			return out, nil
		default:
			// Ignore referrals/intermediate responses.
		}
	}
}

func (c *client) send(id int, opTag byte, body []byte) error {
	msg := append(tlv(0x02, []byte{byte(id >> 8), byte(id)}), tlv(opTag, body)...)
	_, err := c.conn.Write(tlv(0x30, msg))
	return err
}

func (c *client) readMessage() (int, byte, []byte, error) {
	tag, body, err := readTLV(c.br)
	if err != nil {
		return 0, 0, nil, err
	}
	if tag != 0x30 {
		return 0, 0, nil, errors.New("ldap: invalid message")
	}
	r := bodyReader(body)
	idTag, idVal, err := r.next()
	if err != nil || idTag != 0x02 {
		return 0, 0, nil, errors.New("ldap: invalid message id")
	}
	id := 0
	for _, b := range idVal {
		id = id<<8 | int(b)
	}
	opTag, opVal, err := r.next()
	if err != nil {
		return 0, 0, nil, err
	}
	return id, opTag, opVal, nil
}

type byteReader struct {
	b []byte
	i int
}

func bodyReader(b []byte) *byteReader { return &byteReader{b: b} }

func (r *byteReader) next() (byte, []byte, error) {
	if r.i >= len(r.b) {
		return 0, nil, errors.New("ldap: truncated")
	}
	tag := r.b[r.i]
	r.i++
	if r.i >= len(r.b) {
		return 0, nil, errors.New("ldap: truncated")
	}
	lb := r.b[r.i]
	r.i++
	length := 0
	if lb&0x80 == 0 {
		length = int(lb)
	} else {
		n := int(lb & 0x7f)
		if n == 0 || n > 4 || r.i+n > len(r.b) {
			return 0, nil, errors.New("ldap: bad length")
		}
		for k := 0; k < n; k++ {
			length = length<<8 | int(r.b[r.i])
			r.i++
		}
	}
	if r.i+length > len(r.b) {
		return 0, nil, errors.New("ldap: truncated value")
	}
	val := r.b[r.i : r.i+length]
	r.i += length
	return tag, val, nil
}

func readTLV(br *bufio.Reader) (byte, []byte, error) {
	tag, err := br.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	lb, err := br.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	length := 0
	if lb&0x80 == 0 {
		length = int(lb)
	} else {
		n := int(lb & 0x7f)
		if n == 0 || n > 4 {
			return 0, nil, errors.New("ldap: bad length")
		}
		for i := 0; i < n; i++ {
			b, err := br.ReadByte()
			if err != nil {
				return 0, nil, err
			}
			length = length<<8 | int(b)
		}
	}
	if length < 0 || length > 16<<20 {
		return 0, nil, errors.New("ldap: message too large")
	}
	buf := make([]byte, length)
	if _, err := br.Read(buf); err != nil {
		return 0, nil, err
	}
	return tag, buf, nil
}

func tlv(tag byte, val []byte) []byte {
	out := []byte{tag}
	n := len(val)
	if n < 128 {
		out = append(out, byte(n))
	} else {
		var lb []byte
		for x := n; x > 0; x >>= 8 {
			lb = append([]byte{byte(x)}, lb...)
		}
		out = append(out, 0x80|byte(len(lb)))
		out = append(out, lb...)
	}
	return append(out, val...)
}

func parseResult(body []byte) (code int, matchedDN, msg string, err error) {
	r := bodyReader(body)
	t, v, err := r.next()
	if err != nil || t != 0x0a {
		return 0, "", "", errors.New("ldap: bad result")
	}
	for _, b := range v {
		code = code<<8 | int(b)
	}
	if _, _, err = r.next(); err != nil { // matchedDN
		return 0, "", "", err
	}
	t, v, err = r.next() // diagnosticMessage
	if err != nil || t != 0x04 {
		return 0, "", "", errors.New("ldap: bad result")
	}
	return code, matchedDN, string(v), nil
}

func parseSearchEntry(body []byte) (entry, error) {
	r := bodyReader(body)
	t, dn, err := r.next()
	if err != nil || t != 0x04 {
		return entry{}, errors.New("ldap: bad search entry")
	}
	e := entry{dn: string(dn), attrs: map[string][]string{}}
	attrsTag, attrs, err := r.next()
	if err != nil || attrsTag != 0x30 {
		return entry{}, errors.New("ldap: bad attributes")
	}
	ar := bodyReader(attrs)
	for ar.i < len(ar.b) {
		attrTag, attrVal, err := ar.next()
		if err != nil {
			return entry{}, err
		}
		if attrTag != 0x30 {
			continue
		}
		pr := bodyReader(attrVal)
		nameTag, nameVal, err := pr.next()
		if err != nil || nameTag != 0x04 {
			continue
		}
		valTag, valSet, err := pr.next()
		if err != nil || valTag != 0x31 {
			continue
		}
		vr := bodyReader(valSet)
		for vr.i < len(vr.b) {
			vt, vv, err := vr.next()
			if err != nil {
				break
			}
			if vt == 0x04 {
				e.attrs[strings.ToLower(string(nameVal))] = append(e.attrs[strings.ToLower(string(nameVal))], string(vv))
			}
		}
	}
	return e, nil
}

func encodeFilter(filter string) ([]byte, error) {
	filter = strings.TrimSpace(filter)
	if len(filter) < 2 || filter[0] != '(' {
		return nil, errors.New("ldap: invalid filter")
	}
	f := &filterParser{s: filter}
	tag, val, err := f.parseItem()
	if err != nil {
		return nil, err
	}
	return tlv(tag, val), nil
}

type filterParser struct{ s string }

func (p *filterParser) parseItem() (byte, []byte, error) {
	if len(p.s) == 0 || p.s[0] != '(' {
		return 0, nil, errors.New("ldap: filter missing (")
	}
	p.s = p.s[1:]
	if len(p.s) == 0 {
		return 0, nil, errors.New("ldap: bad filter")
	}
	switch p.s[0] {
	case '&', '|':
		op := p.s[0]
		p.s = p.s[1:]
		var kids []byte
		for len(p.s) > 0 && p.s[0] == '(' {
			tag, val, err := p.parseItem()
			if err != nil {
				return 0, nil, err
			}
			kids = append(kids, tlv(tag, val)...)
		}
		if len(p.s) == 0 || p.s[0] != ')' {
			return 0, nil, errors.New("ldap: bad filter")
		}
		p.s = p.s[1:]
		tag := byte(0xa0)
		if op == '|' {
			tag = 0xa1
		}
		return tag, kids, nil
	case '!':
		p.s = p.s[1:]
		tag, val, err := p.parseItem()
		if err != nil {
			return 0, nil, err
		}
		if len(p.s) == 0 || p.s[0] != ')' {
			return 0, nil, errors.New("ldap: bad filter")
		}
		p.s = p.s[1:]
		return 0xa2, tlv(tag, val), nil
	default:
		end := strings.IndexByte(p.s, ')')
		if end < 0 {
			return 0, nil, errors.New("ldap: bad filter")
		}
		expr := p.s[:end]
		p.s = p.s[end+1:]
		eq := strings.IndexByte(expr, '=')
		if eq <= 0 {
			return 0, nil, errors.New("ldap: unsupported filter")
		}
		attr := strings.TrimSpace(expr[:eq])
		value := expr[eq+1:]
		var body []byte
		body = append(body, tlv(0x04, []byte(attr))...)
		body = append(body, decodeFilterValue(value)...)
		return 0xa3, body, nil
	}
}

func decodeFilterValue(v string) []byte {
	var out []byte
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+2 < len(v) {
			var b byte
			fmt.Sscanf(v[i+1:i+3], "%02x", &b)
			out = append(out, b)
			i += 2
			continue
		}
		out = append(out, v[i])
	}
	return tlv(0x04, out)
}
