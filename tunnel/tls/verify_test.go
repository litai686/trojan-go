package tls

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"

	"github.com/p4gefau1t/trojan-go/config"
)

func newTestCertificate(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, notBefore, notAfter time.Time, dnsName string) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(notBefore.UnixNano()),
		Subject:      pkix.Name{CommonName: dnsName},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if dnsName != "" {
		template.DNSNames = []string{dnsName}
	}
	if ca == nil {
		template.Subject = pkix.Name{CommonName: "test-ca"}
		template.SerialNumber = big.NewInt(1)
		template.IsCA = true
		template.BasicConstraintsValid = true
		template.KeyUsage |= x509.KeyUsageCertSign
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return cert, key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, key
}

func TestVerifyPeerCertificatesIgnoresExpiry(t *testing.T) {
	now := time.Now()
	ca, caKey := newTestCertificate(t, nil, nil, now.Add(-48*time.Hour), now.Add(48*time.Hour), "")
	leaf, _ := newTestCertificate(t, ca, caKey, now.Add(-48*time.Hour), now.Add(-time.Hour), "example.com")
	roots := x509.NewCertPool()
	roots.AddCert(ca)

	if err := verifyPeerCertificates([]*x509.Certificate{leaf}, roots, "example.com"); err != nil {
		t.Fatalf("expired leaf should verify when expiry is skipped: %v", err)
	}
	if err := verifyRawPeerCertificates([][]byte{leaf.Raw, ca.Raw}, roots, "example.com"); err != nil {
		t.Fatalf("raw expired chain should verify when expiry is skipped: %v", err)
	}

	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:       roots,
		DNSName:     "example.com",
		CurrentTime: now,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err == nil {
		t.Fatal("standard verification should reject the expired leaf")
	}
}

func TestVerifyPeerCertificatesRejectsHostnameMismatch(t *testing.T) {
	now := time.Now()
	ca, caKey := newTestCertificate(t, nil, nil, now.Add(-48*time.Hour), now.Add(48*time.Hour), "")
	leaf, _ := newTestCertificate(t, ca, caKey, now.Add(-48*time.Hour), now.Add(-time.Hour), "example.com")
	roots := x509.NewCertPool()
	roots.AddCert(ca)

	if err := verifyPeerCertificates([]*x509.Certificate{leaf}, roots, "other.example"); err == nil {
		t.Fatal("hostname mismatch should fail")
	}
}

func TestDefaultTLSConfigSkipsExpiry(t *testing.T) {
	ctx, err := config.WithJSONConfig(context.Background(), []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.FromContext(ctx, Name).(*Config)
	if !cfg.TLS.Verify || !cfg.TLS.VerifySkipExpiry {
		t.Fatalf("defaults should verify while skipping expiry, got verify=%v skip=%v", cfg.TLS.Verify, cfg.TLS.VerifySkipExpiry)
	}
}
