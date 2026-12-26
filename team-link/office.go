package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

func peer(c tls.ConnectionState) string {
	if len(c.PeerCertificates) == 0 {
		return ""
	}
	return fingerprint(c.PeerCertificates[0].Raw)
}

// shareOffice opens an encrypted door on the network. Every computer shows its own certificate.
func shareOffice(st *Store, kit http.Handler, port string) (stop func(), err error) {
	cert, err := st.get().Me.tls()
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAnyClientCert, SessionTicketsDisabled: true},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who := peer(*r.TLS)
			door(st, kit, func() (Computer, bool) {
				return st.get().computer(func(c Computer) bool { return c.Office != "" && c.Office == who })
			}, who).ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go srv.ServeTLS(l, "", "")
	return func() { srv.Close() }, nil
}

// officeRoute sends requests to the lead's computer, and to no other.
func officeRoute(me Identity, code Code) (http.RoundTripper, error) {
	cert, err := me.tls()
	if err != nil {
		return nil, err
	}
	conf := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert},
		// The certificate is checked below, against the one in the join code.
		InsecureSkipVerify: true,
		VerifyConnection: func(c tls.ConnectionState) error {
			if peer(c) != code.Office {
				return errors.New("this is not the lead's computer")
			}
			return nil
		}}
	return &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute, ResponseHeaderTimeout: time.Minute,
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var last error
			for _, at := range code.At {
				d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 4 * time.Second}, Config: conf}
				try, cancel := context.WithTimeout(ctx, 6*time.Second)
				c, err := d.DialContext(try, "tcp", at)
				cancel()
				if err == nil {
					return c, nil
				}
				last = err
			}
			return nil, last
		}}, nil
}

// addresses lists where colleagues may find this computer: its name, then its numbers.
func addresses(port string) []string {
	var out []string
	if h, err := os.Hostname(); err == nil && h != "" && !strings.EqualFold(h, "localhost") {
		out = append(out, net.JoinHostPort(h, port))
	}
	list, _ := net.InterfaceAddrs()
	for _, a := range list {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() && n.IP.To4() != nil && len(out) < 5 {
			out = append(out, net.JoinHostPort(n.IP.String(), port))
		}
	}
	return out
}

func loopback(hostport string) bool {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return h == "localhost" || ip != nil && ip.IsLoopback()
}
