package gb28181

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/netip"
	"testing"
	"time"
)

func sipTLSFixture(t *testing.T) (certificate, key, ca string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Stream Analyzer Test"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{"localhost"}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	key = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: mustECKey(t, private)}))
	ca = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return ca, key, ca
}

func mustECKey(t *testing.T, key *ecdsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestSIPTLSRegistration(t *testing.T) {
	const platformID = "34020000002000000001"
	const deviceID = "34020000001320000001"
	const channel = "34020000001320000002"
	certificate, key, ca := sipTLSFixture(t)
	platform := &PlatformManager{}
	t.Cleanup(platform.Close)
	if err := platform.Start(PlatformConfig{PlatformID: platformID, DeviceID: deviceID, SIPTransport: "tls", TLSCertificatePEM: certificate, TLSKeyPEM: key}); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort(platform.Status().Address)
	wrong := &Manager{}
	if err := wrong.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, SIPTransport: "tls", TLSServerName: "localhost", RegisterTimeoutMS: 1000}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && wrong.Status().State != "failed" {
		time.Sleep(20 * time.Millisecond)
	}
	if wrong.Status().State != "failed" {
		wrong.Close()
		t.Fatal("untrusted SIP TLS certificate was accepted")
	}
	wrong.Close()
	trusted := &Manager{}
	t.Cleanup(trusted.Close)
	if err := trusted.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, SIPTransport: "tls", TLSCAPEM: ca, TLSServerName: "localhost"}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && trusted.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	if trusted.Status().State != "registered" {
		t.Fatalf("trusted SIP TLS registration failed: %+v", trusted.Status())
	}
	if err := platform.Preview(PreviewConfig{ChannelID: channel, WindowMS: 1300}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		preview := platform.Status().Preview
		if preview != nil && preview.Media.Keyframes > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("SIP TLS media failed: %+v", platform.Status().Preview)
}

func TestIPv6RegistrationAndRTP(t *testing.T) {
	probe, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.ParseIP("::1")})
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	_ = probe.Close()
	const platformID = "34020000002000000001"
	const deviceID = "34020000001320000001"
	const channel = "34020000001320000002"
	platform := &PlatformManager{}
	t.Cleanup(platform.Close)
	if err := platform.Start(PlatformConfig{PlatformID: platformID, DeviceID: deviceID, IP: "::1"}); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort(platform.Status().Address)
	devices := &Manager{}
	t.Cleanup(devices.Close)
	if err := devices.Start(Config{PlatformHost: "::1", PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, LocalIP: "::1"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) && devices.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	if devices.Status().State != "registered" {
		t.Fatalf("IPv6 registration failed: %+v", devices.Status())
	}
	if err := platform.Preview(PreviewConfig{ChannelID: channel, WindowMS: 1300}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		preview := platform.Status().Preview
		if preview != nil && preview.Media.Packets > 0 && preview.Media.Keyframes > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("IPv6 media failed: %+v", platform.Status().Preview)
}
