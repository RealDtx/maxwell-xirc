package irc

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

// readTimeout ends a connection that stays silent. pingLoop sends a PING every
// 30s, so a live server always answers in time.
const readTimeout = 3 * time.Minute

// A write that takes longer than this ends the connection: the server has
// stopped reading. QUIT is a courtesy and gets less.
const (
	writeTimeout = 10 * time.Second
	quitTimeout  = time.Second
)

// RawClient is a minimal stdlib IRC client implementing IRCClient.
type RawClient struct {
	addr      string // host:port
	nick      string
	user      string
	realname  string
	useTLS    bool
	tlsVerify bool
	rootCAs   *x509.CertPool // nil: the system's; tests set their own

	// SASL credentials — set to enable SASL PLAIN authentication.
	saslUser string
	saslPass string

	// NickServ password — set to enable NickServ IDENTIFY after connect.
	nickServPass string

	onMessage    func(nick, target, msg string)
	onNotice     func(nick, target, msg string)
	onConnect    func()
	onDisconnect func()
	onRaw        func(line string)

	mu     sync.Mutex
	conn   net.Conn
	ctx    context.Context // cancelled by Close: ends the dial, and the end is ours
	cancel context.CancelFunc

	writeMu sync.Mutex // one write at a time: they would share the conn's write deadline

	readTimeout  time.Duration // a field so tests can shorten it
	writeTimeout time.Duration // likewise
}

// RawClientConfig holds connection parameters.
type RawClientConfig struct {
	Addr         string // host:port
	Nick         string
	User         string
	Realname     string
	UseTLS       bool
	TLSVerify    bool   // check the server certificate; off accepts any
	SASLUser     string // leave empty to skip SASL
	SASLPass     string
	NickServPass string // leave empty to skip NickServ
}

// NewRawClient creates a new RawClient.
func NewRawClient(cfg RawClientConfig) *RawClient {
	ctx, cancel := context.WithCancel(context.Background())
	return &RawClient{
		addr:         cfg.Addr,
		nick:         cfg.Nick,
		user:         cfg.User,
		realname:     cfg.Realname,
		useTLS:       cfg.UseTLS,
		tlsVerify:    cfg.TLSVerify,
		saslUser:     cfg.SASLUser,
		saslPass:     cfg.SASLPass,
		nickServPass: cfg.NickServPass,
		ctx:          ctx,
		cancel:       cancel,
		readTimeout:  readTimeout,
		writeTimeout: writeTimeout,
	}
}

func (c *RawClient) OnMessage(fn func(string, string, string)) { c.onMessage = fn }
func (c *RawClient) OnNotice(fn func(string, string, string))  { c.onNotice = fn }
func (c *RawClient) OnConnect(fn func())                       { c.onConnect = fn }
func (c *RawClient) OnDisconnect(fn func())                    { c.onDisconnect = fn }
func (c *RawClient) OnRaw(fn func(string))                     { c.onRaw = fn }
func (c *RawClient) Nick() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nick
}

func (c *RawClient) setNick(nick string) {
	c.mu.Lock() // Nick() is read from other goroutines
	defer c.mu.Unlock()
	c.nick = nick
}

// followNick adopts the nick the server says is ours: in its welcome, and when
// it reports that we were renamed (by /nick or by services).
func (c *RawClient) followNick(l *ircLine) {
	var nick string
	switch {
	case l.command == "001" && len(l.params) > 0:
		nick = l.params[0]
	case l.command == "NICK" && strings.EqualFold(l.prefix.nick, c.nick):
		nick = l.trailing
		if nick == "" && len(l.params) > 0 {
			nick = l.params[0]
		}
	}
	if nick != "" {
		c.setNick(nick)
	}
}

func (c *RawClient) dial() (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 30 * time.Second} // covers the TLS handshake, too
	if c.useTLS {
		host, _, _ := net.SplitHostPort(c.addr)
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: &tls.Config{
			ServerName: host,
			RootCAs:    c.rootCAs,
			// Off is a per-server choice: many IRC servers use self-signed certs.
			// Never retried without verification when it fails.
			InsecureSkipVerify: !c.tlsVerify, //nolint:gosec
		}}
		conn, err := tlsDialer.DialContext(c.ctx, "tcp", c.addr)
		var bad *tls.CertificateVerificationError
		if errors.As(err, &bad) {
			return nil, fmt.Errorf(`certificate of %s could not be verified: turn off "Verify certificate" for this server if you trust it (%w)`, host, err)
		}
		return conn, err
	}
	return dialer.DialContext(c.ctx, "tcp", c.addr)
}

func (c *RawClient) send(conn net.Conn, format string, args ...interface{}) {
	c.writeLine(conn, fmt.Sprintf(format, args...))
}

// writeLine is the single exit to the wire. A line carrying CR/LF/NUL (e.g.
// from a user-supplied target or message) is dropped, never split into
// extra IRC commands.
func (c *RawClient) writeLine(conn net.Conn, line string) {
	if HasLineBreak(line) {
		log.Printf("irc send refused: line contains CR/LF/NUL: %.80q", line)
		return
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	write(conn, line, c.writeTimeout)
}

// write puts one line on the wire; the caller holds writeMu. A failed write
// ends the connection, which makes Connect return.
func write(conn net.Conn, line string, timeout time.Duration) {
	conn.SetWriteDeadline(time.Now().Add(timeout))
	if _, err := fmt.Fprintf(conn, "%s\r\n", line); err != nil {
		log.Printf("irc send error: %v", err)
		hangUp(conn)
	}
}

// hangUp closes the socket without a goodbye: closing a TLS conn would first try
// to send one, and block if the server is not reading.
func hangUp(conn net.Conn) {
	if t, ok := conn.(*tls.Conn); ok {
		conn = t.NetConn()
	}
	conn.Close()
}

// Connect connects and blocks until disconnected.
// SASL PLAIN is used when SASLUser/SASLPass are set; otherwise plain registration.
// NickServ IDENTIFY is sent after successful registration when NickServPass is set.
func (c *RawClient) Connect() error {
	conn, err := c.dial()
	// Checked under mu: a Close from here on finds conn and closes it.
	c.mu.Lock()
	closed := c.ctx.Err() != nil
	if !closed && err == nil {
		c.conn = conn
	}
	c.mu.Unlock()
	if closed { // while we were dialing: say nothing to the server
		if err == nil {
			conn.Close()
		}
		return nil
	}
	if err != nil {
		return err
	}

	defer func() {
		conn.Close()
		c.mu.Lock()
		c.conn = nil
		c.mu.Unlock()
		if c.onDisconnect != nil {
			c.onDisconnect()
		}
	}()

	useSASL := c.saslUser != "" && c.saslPass != ""

	if useSASL {
		c.send(conn, "CAP REQ :sasl")
	}
	c.send(conn, "NICK %s", c.nick)
	c.send(conn, "USER %s 0 * :%s", c.user, c.realname)

	registered := false
	scanner := bufio.NewScanner(conn)
	scan := func() bool {
		conn.SetReadDeadline(time.Now().Add(c.readTimeout))
		return scanner.Scan()
	}
	for scan() {
		line := scanner.Text()
		parsed := parseLine(line)
		if parsed != nil {
			c.followNick(parsed) // first: the handlers compare lines with Nick()
		}
		if c.onRaw != nil {
			c.onRaw(line)
		}
		if parsed == nil {
			continue
		}

		switch parsed.command {
		case "PING":
			token := parsed.trailing
			if token == "" && len(parsed.params) > 0 {
				token = parsed.params[0]
			}
			c.send(conn, "PONG :%s", token)

		case "CAP":
			// CAP * ACK :sasl — server confirmed SASL capability
			if useSASL && strings.Contains(parsed.trailing, "sasl") && slices.Contains(parsed.params, "NAK") {
				return fmt.Errorf("server does not support SASL")
			}
			if useSASL && strings.Contains(parsed.trailing, "sasl") && slices.Contains(parsed.params, "ACK") {
				c.send(conn, "AUTHENTICATE PLAIN")
			}

		case "AUTHENTICATE":
			// Server is ready for our AUTHENTICATE payload
			// The challenge is usually "AUTHENTICATE +", but some servers send it without a colon.
			if useSASL && (parsed.trailing == "+" || len(parsed.params) > 0 && parsed.params[0] == "+") {
				payload := base64.StdEncoding.EncodeToString(
					[]byte(fmt.Sprintf("%s\x00%s\x00%s", c.saslUser, c.saslUser, c.saslPass)))
				c.send(conn, "AUTHENTICATE %s", payload)
			}

		case "903": // RPL_SASLSUCCESS
			c.send(conn, "CAP END")

		case "904", "905": // ERR_SASLFAIL / ERR_SASLTOOLONG
			return fmt.Errorf("SASL authentication failed")

		case "001": // RPL_WELCOME — registration complete
			if !registered {
				registered = true
				if c.nickServPass != "" {
					c.send(conn, "PRIVMSG NickServ :IDENTIFY %s", c.nickServPass)
				}
				if c.onConnect != nil {
					c.onConnect()
				}
			}

		case "PRIVMSG":
			if len(parsed.params) < 1 {
				continue
			}
			target := parsed.params[0]
			if c.onMessage != nil {
				c.onMessage(parsed.prefix.nick, target, parsed.trailing)
			}

		case "NOTICE":
			if len(parsed.params) < 1 {
				continue
			}
			target := parsed.params[0]
			if c.onNotice != nil {
				c.onNotice(parsed.prefix.nick, target, parsed.trailing)
			}

		case "433": // ERR_NICKNAMEINUSE
			// Later on the server keeps our old nick, and so do we.
			if !registered {
				c.setNick(c.nick + "_")
				c.send(conn, "NICK %s", c.nick)
			}

		case "ERROR":
			return fmt.Errorf("server error: %s", parsed.trailing)
		}

		if c.ctx.Err() != nil {
			return nil
		}
	}

	if c.ctx.Err() != nil {
		return nil // we closed it
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.EOF // the server hung up: an error, so the caller reconnects
}

func (c *RawClient) Close() {
	c.cancel() // first: ends a dial, and tells Connect it was us
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return
	}
	// A writer that holds the conn may be stuck: do not queue behind it, closing
	// the socket releases it.
	if !c.writeMu.TryLock() {
		hangUp(conn)
		return
	}
	defer c.writeMu.Unlock()
	write(conn, "QUIT :bye", quitTimeout)
	conn.Close()
}

func (c *RawClient) Join(channel, key string) {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return
	}
	if key != "" {
		c.send(conn, "JOIN %s %s", channel, key)
	} else {
		c.send(conn, "JOIN %s", channel)
	}
}

func (c *RawClient) Part(channel string) {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return
	}
	c.send(conn, "PART %s", channel)
}

func (c *RawClient) Privmsg(target, message string) {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return
	}
	c.send(conn, "PRIVMSG %s :%s", target, message)
}

func (c *RawClient) SendLine(line string) {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return
	}
	c.writeLine(conn, line)
}

// ircPrefix holds parsed prefix info.
type ircPrefix struct {
	nick string
	user string
	host string
}

// ircLine is a parsed IRC message.
type ircLine struct {
	prefix   ircPrefix
	command  string
	params   []string
	trailing string
}

// parseLine parses a raw IRC line per RFC 1459.
func parseLine(line string) *ircLine {
	if line == "" {
		return nil
	}
	result := &ircLine{}

	// Tags (IRCv3) — skip them
	if strings.HasPrefix(line, "@") {
		idx := strings.Index(line, " ")
		if idx < 0 {
			return nil
		}
		line = line[idx+1:]
	}

	// Prefix
	if strings.HasPrefix(line, ":") {
		idx := strings.Index(line, " ")
		if idx < 0 {
			return nil
		}
		prefixStr := line[1:idx]
		line = line[idx+1:]
		if i := strings.Index(prefixStr, "!"); i >= 0 {
			result.prefix.nick = prefixStr[:i]
			rest := prefixStr[i+1:]
			if j := strings.Index(rest, "@"); j >= 0 {
				result.prefix.user = rest[:j]
				result.prefix.host = rest[j+1:]
			}
		} else {
			result.prefix.nick = prefixStr
		}
	}

	// Trailing
	if idx := strings.Index(line, " :"); idx >= 0 {
		result.trailing = line[idx+2:]
		line = line[:idx]
	}

	// Command + params
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return nil
	}
	result.command = strings.ToUpper(parts[0])
	if len(parts) > 1 {
		result.params = parts[1:]
	}
	return result
}

// HasLineBreak reports whether any s contains CR, LF or NUL — characters that
// would split or truncate an IRC protocol line.
func HasLineBreak(s ...string) bool {
	for _, v := range s {
		if strings.ContainsAny(v, "\r\n\x00") {
			return true
		}
	}
	return false
}
