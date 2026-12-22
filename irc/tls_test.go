package irc

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
)

// selfSignedIRC is a TLS IRC server with a certificate no system trusts. lines
// receives whatever clients manage to send; trusted holds that certificate.
func selfSignedIRC(t *testing.T) (addr string, trusted *x509.CertPool, lines chan string) {
	ts := httptest.NewTLSServer(nil) // only for its certificate
	cert, leaf := ts.TLS.Certificates[0], ts.Certificate()
	ts.Close()
	trusted = x509.NewCertPool()
	trusted.AddCert(leaf)

	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	lines = make(chan string, 20)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				for sc := bufio.NewScanner(c); sc.Scan(); {
					lines <- sc.Text()
					if strings.HasPrefix(sc.Text(), "USER ") {
						c.Write([]byte(":srv 001 n :hi\r\n"))
					}
				}
			}(c)
		}
	}()
	return l.Addr().String(), trusted, lines
}

// connectTLS returns nil once registered, else the error Connect gave up with.
func connectTLS(t *testing.T, c *RawClient) error {
	up := make(chan struct{}, 1)
	c.OnConnect(func() { up <- struct{}{} })
	result := make(chan error, 1)
	go func() { result <- c.Connect() }()
	select {
	case <-up:
		c.Close()
		<-result
		return nil
	case err := <-result:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("neither connected nor failed")
		return nil
	}
}

func TestTLSCertificateVerification(t *testing.T) {
	addr, trusted, lines := selfSignedIRC(t)
	client := func(verify bool) *RawClient {
		return NewRawClient(RawClientConfig{Addr: addr, Nick: "n", User: "n", UseTLS: true,
			TLSVerify: verify, NickServPass: "changeme"})
	}

	err := connectTLS(t, client(true))
	want := `certificate of 127.0.0.1 could not be verified: turn off "Verify certificate" for this server if you trust it`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("unverifiable certificate: err = %v, want %q", err, want)
	}
	select {
	case line := <-lines:
		t.Errorf("sent %q to an unverified server", line)
	case <-time.After(200 * time.Millisecond):
	}

	if err := connectTLS(t, client(false)); err != nil {
		t.Errorf("verification off: %v", err)
	}
	c := client(true)
	c.rootCAs = trusted
	if err := connectTLS(t, c); err != nil {
		t.Errorf("trusted certificate: %v", err)
	}
}

func TestNewIRCClient_PassesTLSVerify(t *testing.T) {
	for _, verify := range []bool{true, false} {
		c := newIRCClient(&db.Server{Host: "irc.example.com", Port: 6697, SSL: true, TLSVerify: verify}).(*RawClient)
		if c.tlsVerify != verify {
			t.Errorf("tlsVerify = %v, want %v", c.tlsVerify, verify)
		}
	}
}
