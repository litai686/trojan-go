package tls

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"io/ioutil"
	"strings"
	"time"

	utls "github.com/refraction-networking/utls"

	"github.com/p4gefau1t/trojan-go/common"
	"github.com/p4gefau1t/trojan-go/config"
	"github.com/p4gefau1t/trojan-go/log"
	"github.com/p4gefau1t/trojan-go/tunnel"
	"github.com/p4gefau1t/trojan-go/tunnel/tls/fingerprint"
	"github.com/p4gefau1t/trojan-go/tunnel/transport"
)

// Client is a tls client
type Client struct {
	verify           bool
	verifySkipExpiry bool
	sni              string
	ca               *x509.CertPool
	cipher           []uint16
	sessionTicket    bool
	reuseSession     bool
	fingerprint      string
	helloID          utls.ClientHelloID
	keyLogger        io.WriteCloser
	underlay         tunnel.Client
	sessionCache     tls.ClientSessionCache
	uSessionCache    utls.ClientSessionCache
	tlsConfig        *tls.Config
	uTLSConfig       *utls.Config
}

func (c *Client) Close() error {
	if c.keyLogger != nil {
		c.keyLogger.Close()
	}
	return c.underlay.Close()
}

func (c *Client) DialPacket(tunnel.Tunnel) (tunnel.PacketConn, error) {
	panic("not supported")
}

func (c *Client) DialConn(_ *tunnel.Address, overlay tunnel.Tunnel) (tunnel.Conn, error) {
	conn, err := c.underlay.DialConn(nil, &Tunnel{})
	if err != nil {
		return nil, common.NewError("tls failed to dial conn").Base(err)
	}

	if c.fingerprint != "" {
		// utls fingerprint
		// utls writes to the config during the handshake (SNI, ALPN, cipher
		// suites, ...), so every connection needs its own copy of it
		utlsConfig := c.uTLSConfig.Clone()
		tlsConn := utls.UClient(conn, utlsConfig, c.helloID)
		conn.SetDeadline(time.Now().Add(handshakeTimeout))
		if err := tlsConn.Handshake(); err != nil {
			conn.Close()
			return nil, common.NewError("tls failed to handshake with remote server").Base(err)
		}
		conn.SetDeadline(time.Time{})
		return &transport.Conn{
			Conn: tlsConn,
		}, nil
	}
	// golang default tls library
	tlsConn := tls.Client(conn, c.tlsConfig)
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	err = tlsConn.Handshake()
	conn.SetDeadline(time.Time{})
	if err != nil {
		conn.Close()
		return nil, common.NewError("tls failed to handshake with remote server").Base(err)
	}
	return &transport.Conn{
		Conn: tlsConn,
	}, nil
}

// NewClient creates a tls client
func NewClient(ctx context.Context, underlay tunnel.Client) (*Client, error) {
	cfg := config.FromContext(ctx, Name).(*Config)

	helloID := utls.ClientHelloID{}
	if cfg.TLS.Fingerprint != "" {
		switch cfg.TLS.Fingerprint {
		case "firefox":
			helloID = utls.HelloFirefox_Auto
		case "chrome":
			helloID = utls.HelloChrome_Auto
		case "ios":
			helloID = utls.HelloIOS_Auto
		default:
			return nil, common.NewError("invalid fingerprint " + cfg.TLS.Fingerprint)
		}
		log.Info("tls fingerprint", cfg.TLS.Fingerprint, "applied")
	}

	if cfg.TLS.SNI == "" {
		cfg.TLS.SNI = cfg.RemoteHost
		log.Warn("tls sni is unspecified")
	}

	client := &Client{
		underlay:         underlay,
		verify:           cfg.TLS.Verify,
		verifySkipExpiry: cfg.TLS.VerifySkipExpiry,
		sni:              cfg.TLS.SNI,
		cipher:           fingerprint.ParseCipher(strings.Split(cfg.TLS.Cipher, ":")),
		sessionTicket:    cfg.TLS.ReuseSession,
		fingerprint:      cfg.TLS.Fingerprint,
		helloID:          helloID,
		sessionCache:     tls.NewLRUClientSessionCache(32),
		uSessionCache:    utls.NewLRUClientSessionCache(32),
	}

	if cfg.TLS.CertPath != "" {
		caCertByte, err := ioutil.ReadFile(cfg.TLS.CertPath)
		if err != nil {
			return nil, common.NewError("failed to load cert file").Base(err)
		}
		client.ca = x509.NewCertPool()
		ok := client.ca.AppendCertsFromPEM(caCertByte)
		if !ok {
			log.Warn("invalid cert list")
		}
		log.Info("using custom cert")

		// print cert info
		pemCerts := caCertByte
		for len(pemCerts) > 0 {
			var block *pem.Block
			block, pemCerts = pem.Decode(pemCerts)
			if block == nil {
				break
			}
			if block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
				continue
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				continue
			}
			log.Trace("issuer:", cert.Issuer, "subject:", cert.Subject)
		}
	}

	if cfg.TLS.CertPath == "" {
		log.Info("cert is unspecified, using default ca list")
	}

	// the configs are immutable once built, so they can be shared by every
	// dial instead of being allocated per connection
	client.tlsConfig = &tls.Config{
		InsecureSkipVerify:     !client.verify,
		ServerName:             client.sni,
		RootCAs:                client.ca,
		KeyLogWriter:           client.keyLogger,
		CipherSuites:           client.cipher,
		SessionTicketsDisabled: !client.sessionTicket,
		ClientSessionCache:     client.sessionCache,
	}
	client.uTLSConfig = &utls.Config{
		RootCAs:            client.ca,
		ServerName:         client.sni,
		InsecureSkipVerify: !client.verify,
		KeyLogWriter:       client.keyLogger,
		ClientSessionCache: client.uSessionCache,
	}
	if client.verify && client.verifySkipExpiry {
		// Verify the chain and hostname manually so an expired certificate does
		// not fail the handshake. InsecureSkipVerify disables the standard
		// verification; the callbacks below must reject every other mismatch.
		client.tlsConfig.InsecureSkipVerify = true
		client.tlsConfig.VerifyConnection = func(state tls.ConnectionState) error {
			return verifyPeerCertificates(state.PeerCertificates, client.ca, client.sni)
		}
		client.uTLSConfig.InsecureSkipVerify = true
		client.uTLSConfig.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			return verifyRawPeerCertificates(rawCerts, client.ca, client.sni)
		}
	}

	log.Debug("tls client created")
	return client, nil
}

func verifyRawPeerCertificates(rawCerts [][]byte, roots *x509.CertPool, dnsName string) error {
	peerCerts := make([]*x509.Certificate, 0, len(rawCerts))
	for _, raw := range rawCerts {
		cert, err := x509.ParseCertificate(raw)
		if err != nil {
			return common.NewError("failed to parse peer certificate").Base(err)
		}
		peerCerts = append(peerCerts, cert)
	}
	return verifyPeerCertificates(peerCerts, roots, dnsName)
}

func verifyPeerCertificates(peerCerts []*x509.Certificate, roots *x509.CertPool, dnsName string) error {
	if len(peerCerts) == 0 {
		return common.NewError("no peer certificates")
	}
	leaf := peerCerts[0]
	verifyTime := time.Now()
	if verifyTime.After(leaf.NotAfter) {
		// Verify the chain at a time when the leaf was still valid, so only the
		// leaf's NotAfter is ignored. NotBefore and every other check still apply.
		verifyTime = leaf.NotAfter.Add(-time.Second)
	}
	intermediates := x509.NewCertPool()
	for _, cert := range peerCerts[1:] {
		intermediates.AddCert(cert)
	}
	_, err := leaf.Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		DNSName:       dnsName,
		CurrentTime:   verifyTime,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	if err != nil {
		return common.NewError("failed to verify peer certificate").Base(err)
	}
	return nil
}
