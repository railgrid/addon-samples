/*
Copyright 2026 The Railgrid Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package probe inspects TLS endpoints and reports certificate validity,
// chain metadata, DNS resolution, and optional HTTP status.
package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	certsv1alpha1 "github.com/railgrid/addon-samples/addons/cert-watch/apis/v1alpha1"
)

const (
	DefaultDialTimeout = 10 * time.Second
	DefaultHTTPTimeout = 10 * time.Second
	maxHTTPBodyDrain   = 64 * 1024
)

// Request describes a single TLS endpoint probe.
type Request struct {
	Host         string
	Port         int
	Path         string
	ProbeMode    certsv1alpha1.ProbeMode
	WarnDays     int
	CriticalDays int
	Now          time.Time
}

// CertificateInfo holds parsed metadata for one certificate in a TLS chain.
type CertificateInfo struct {
	Subject            string    `json:"subject"`
	Issuer             string    `json:"issuer"`
	SerialNumber       string    `json:"serialNumber"`
	NotBefore          time.Time `json:"notBefore"`
	NotAfter           time.Time `json:"notAfter"`
	DNSNames           []string  `json:"dnsNames,omitempty"`
	IPAddresses        []string  `json:"ipAddresses,omitempty"`
	IsCA               bool      `json:"isCA"`
	SignatureAlgorithm string    `json:"signatureAlgorithm,omitempty"`
	PublicKeyAlgorithm string    `json:"publicKeyAlgorithm,omitempty"`
	Version            int       `json:"version"`
}

// Result is the output of probing a WatchedEndpoint.
type Result struct {
	Host          string                       `json:"host"`
	Port          int                          `json:"port"`
	ProbeMode     certsv1alpha1.ProbeMode      `json:"probeMode"`
	Health        certsv1alpha1.EndpointHealth `json:"health"`
	Subject       string                       `json:"subject,omitempty"`
	Issuer        string                       `json:"issuer,omitempty"`
	NotBefore     *time.Time                   `json:"notBefore,omitempty"`
	NotAfter      *time.Time                   `json:"notAfter,omitempty"`
	DaysRemaining int                          `json:"daysRemaining"`
	SANs          []string                     `json:"sans,omitempty"`
	HTTPStatus    int                          `json:"httpStatus,omitempty"`
	ResolvedIPs   []string                     `json:"resolvedIPs,omitempty"`
	CheckedAt     time.Time                    `json:"checkedAt"`
	Error         string                       `json:"error,omitempty"`
	TLSVersion    string                       `json:"tlsVersion,omitempty"`
	CipherSuite   string                       `json:"cipherSuite,omitempty"`
	Verified      bool                         `json:"verified"`
	Chain         []CertificateInfo            `json:"chain,omitempty"`
}

// Prober probes a TLS endpoint and returns its certificate and reachability state.
type Prober interface {
	Probe(ctx context.Context, req Request) Result
}

// RequestFromEndpoint builds a normalized probe.Request from a WatchedEndpoint.
func RequestFromEndpoint(ep *certsv1alpha1.WatchedEndpoint, now time.Time) Request {
	return Request{
		Host:         strings.TrimSpace(ep.Spec.Host),
		Port:         ep.EffectivePort(),
		Path:         strings.TrimSpace(ep.Spec.Path),
		ProbeMode:    ep.EffectiveProbeMode(),
		WarnDays:     ep.EffectiveWarnDays(),
		CriticalDays: ep.EffectiveCriticalDays(),
		Now:          now,
	}
}

// DaysRemaining returns floored whole days until notAfter relative to now.
// Expired certificates yield negative values (or 0 within the final 24h after expiry if rounded; Floor yields -1).
func DaysRemaining(notAfter, now time.Time) int {
	return int(math.Floor(notAfter.Sub(now).Hours() / 24))
}

// ClassifyHealth maps days remaining and thresholds to an EndpointHealth value.
func ClassifyHealth(daysRemaining, warnDays, criticalDays int) certsv1alpha1.EndpointHealth {
	if warnDays <= 0 {
		warnDays = certsv1alpha1.DefaultWarnDaysBeforeExpiry
	}
	if criticalDays <= 0 {
		criticalDays = certsv1alpha1.DefaultCriticalDaysExpiry
	}
	if criticalDays > warnDays {
		criticalDays = warnDays
	}
	if daysRemaining <= criticalDays {
		return certsv1alpha1.HealthCritical
	}
	if daysRemaining <= warnDays {
		return certsv1alpha1.HealthWarning
	}
	return certsv1alpha1.HealthHealthy
}

// MultiProber routes requests to LiveProber or MockProber based on ProbeMode.
type MultiProber struct {
	Live Prober
	Mock Prober
}

// NewMultiProber returns a Prober supporting both live and mock modes.
func NewMultiProber() *MultiProber {
	return &MultiProber{
		Live: &LiveProber{},
		Mock: &MockProber{},
	}
}

// Probe dispatches to Mock when ProbeMode is "mock", otherwise Live.
func (m *MultiProber) Probe(ctx context.Context, req Request) Result {
	if req.ProbeMode == certsv1alpha1.ProbeModeMock {
		if m.Mock != nil {
			return m.Mock.Probe(ctx, req)
		}
		return (&MockProber{}).Probe(ctx, req)
	}
	if m.Live != nil {
		return m.Live.Probe(ctx, req)
	}
	return (&LiveProber{}).Probe(ctx, req)
}

// LiveProber connects over real TCP/TLS, resolves DNS, inspects the peer certificate
// chain, and optionally executes an HTTP GET check.
type LiveProber struct {
	DialTimeout time.Duration
	HTTPTimeout time.Duration
	TLSConfig   *tls.Config
	Resolver    *net.Resolver
	Now         func() time.Time
}

func (p *LiveProber) now(req Request) time.Time {
	if !req.Now.IsZero() {
		return req.Now.UTC()
	}
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

func (p *LiveProber) Probe(ctx context.Context, req Request) Result {
	checkedAt := p.now(req)
	port := req.Port
	if port <= 0 {
		port = certsv1alpha1.DefaultPort
	}
	host := strings.TrimSpace(req.Host)
	res := Result{
		Host:      host,
		Port:      port,
		ProbeMode: certsv1alpha1.ProbeModeLive,
		Health:    certsv1alpha1.HealthUnreachable,
		CheckedAt: checkedAt,
	}
	if host == "" {
		res.Error = "host is required"
		return res
	}

	dialTimeout := p.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = DefaultDialTimeout
	}
	httpTimeout := p.HTTPTimeout
	if httpTimeout <= 0 {
		httpTimeout = DefaultHTTPTimeout
	}

	resolver := p.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}

	// DNS lookup (literal IPs return immediately without hitting DNS).
	if ip := net.ParseIP(host); ip != nil {
		res.ResolvedIPs = []string{ip.String()}
	} else {
		dnsCtx, cancel := context.WithTimeout(ctx, dialTimeout)
		ips, err := resolver.LookupHost(dnsCtx, host)
		cancel()
		if err != nil {
			res.Error = fmt.Sprintf("dns lookup failed for %s: %v", host, err)
			return res
		}
		sort.Strings(ips)
		res.ResolvedIPs = ips
	}

	tlsCfg := p.buildTLSConfig(host)
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: dialTimeout},
		Config:    tlsCfg,
	}

	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	rawConn, err := dialer.DialContext(dialCtx, "tcp", addr)
	cancel()
	if err != nil {
		res.Error = fmt.Sprintf("tls dial failed for %s: %v", addr, err)
		return res
	}
	defer func() { _ = rawConn.Close() }()

	conn, ok := rawConn.(*tls.Conn)
	if !ok {
		res.Error = fmt.Sprintf("unexpected connection type %T from tls dialer", rawConn)
		return res
	}

	state := conn.ConnectionState()
	res.TLSVersion = tlsVersionName(state.Version)
	res.CipherSuite = tls.CipherSuiteName(state.CipherSuite)
	res.Verified = !tlsCfg.InsecureSkipVerify

	if len(state.PeerCertificates) == 0 {
		res.Error = "server returned no peer certificates"
		return res
	}

	chain := make([]CertificateInfo, 0, len(state.PeerCertificates))
	for _, cert := range state.PeerCertificates {
		chain = append(chain, certToInfo(cert))
	}
	res.Chain = chain

	leaf := state.PeerCertificates[0]
	nb := leaf.NotBefore.UTC()
	na := leaf.NotAfter.UTC()
	res.Subject = formatSubject(leaf.Subject.CommonName, leaf.Subject.String())
	res.Issuer = formatSubject(leaf.Issuer.CommonName, leaf.Issuer.String())
	res.NotBefore = &nb
	res.NotAfter = &na
	res.DaysRemaining = DaysRemaining(na, checkedAt)
	res.SANs = extractSANs(leaf)
	res.Health = ClassifyHealth(res.DaysRemaining, req.WarnDays, req.CriticalDays)

	if path := strings.TrimSpace(req.Path); path != "" {
		statusCode, httpErr := p.probeHTTP(ctx, host, port, path, tlsCfg, httpTimeout)
		if httpErr != nil {
			res.Error = fmt.Sprintf("http check failed for %s: %v", path, httpErr)
		} else {
			res.HTTPStatus = statusCode
		}
	}

	return res
}

func (p *LiveProber) buildTLSConfig(host string) *tls.Config {
	var cfg *tls.Config
	if p.TLSConfig != nil {
		cfg = p.TLSConfig.Clone()
	} else {
		cfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if cfg.ServerName == "" && net.ParseIP(host) == nil {
		cfg.ServerName = host
	}
	return cfg
}

func (p *LiveProber) probeHTTP(ctx context.Context, host string, port int, path string, tlsCfg *tls.Config, timeout time.Duration) (int, error) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	target := fmt.Sprintf("https://%s%s", net.JoinHostPort(host, strconv.Itoa(port)), path)

	transport := &http.Transport{
		TLSClientConfig:   tlsCfg.Clone(),
		ForceAttemptHTTP2: true,
		DialContext: (&net.Dialer{
			Timeout: timeout,
		}).DialContext,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			return nil
		},
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, err
	}
	httpReq.Header.Set("User-Agent", "railgrid-addon-cert-watch/1.0")

	resp, err := client.Do(httpReq)
	if err != nil {
		return 0, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxHTTPBodyDrain))
		_ = resp.Body.Close()
	}()
	return resp.StatusCode, nil
}

func certToInfo(cert *x509.Certificate) CertificateInfo {
	ips := make([]string, 0, len(cert.IPAddresses))
	for _, ip := range cert.IPAddresses {
		ips = append(ips, ip.String())
	}
	dns := append([]string(nil), cert.DNSNames...)
	sort.Strings(dns)
	sort.Strings(ips)
	return CertificateInfo{
		Subject:            formatSubject(cert.Subject.CommonName, cert.Subject.String()),
		Issuer:             formatSubject(cert.Issuer.CommonName, cert.Issuer.String()),
		SerialNumber:       cert.SerialNumber.Text(16),
		NotBefore:          cert.NotBefore.UTC(),
		NotAfter:           cert.NotAfter.UTC(),
		DNSNames:           dns,
		IPAddresses:        ips,
		IsCA:               cert.IsCA,
		SignatureAlgorithm: cert.SignatureAlgorithm.String(),
		PublicKeyAlgorithm: cert.PublicKeyAlgorithm.String(),
		Version:            cert.Version,
	}
}

func extractSANs(cert *x509.Certificate) []string {
	out := make([]string, 0, len(cert.DNSNames)+len(cert.IPAddresses))
	out = append(out, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		out = append(out, ip.String())
	}
	sort.Strings(out)
	return out
}

func formatSubject(cn, dn string) string {
	if strings.TrimSpace(cn) != "" {
		return cn
	}
	return dn
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	default:
		return fmt.Sprintf("0x%04x", v)
	}
}

// MockProber returns deterministic demo certificate results keyed by host.
// Healthy (~240d), warning (~18d), critical (~3d), and unreachable scenarios
// are supported so demos and tests work offline without external network access.
type MockProber struct {
	Now func() time.Time
}

func (p *MockProber) now(req Request) time.Time {
	if !req.Now.IsZero() {
		return req.Now.UTC()
	}
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

func (p *MockProber) Probe(_ context.Context, req Request) Result {
	checkedAt := p.now(req)
	port := req.Port
	if port <= 0 {
		port = certsv1alpha1.DefaultPort
	}
	host := strings.TrimSpace(req.Host)
	res := Result{
		Host:      host,
		Port:      port,
		ProbeMode: certsv1alpha1.ProbeModeMock,
		CheckedAt: checkedAt,
	}
	if host == "" {
		res.Health = certsv1alpha1.HealthUnreachable
		res.Error = "host is required"
		return res
	}

	lower := strings.ToLower(host)
	if strings.Contains(lower, "unreachable") || strings.Contains(lower, "offline") || strings.Contains(lower, "down") {
		res.Health = certsv1alpha1.HealthUnreachable
		res.ResolvedIPs = []string{"203.0.113.99"}
		res.Error = fmt.Sprintf("tls dial failed for %s:%d: i/o timeout (mock)", host, port)
		return res
	}

	daysLeft := 240
	ip := "203.0.113.10"
	issuer := "Railgrid Demo Intermediate CA"
	serial := "4a8f10c2e9b1001"
	switch {
	case strings.Contains(lower, "critical") || strings.Contains(lower, "urgent") || strings.Contains(lower, "legacy") || strings.Contains(lower, "expired"):
		daysLeft = 3
		ip = "203.0.113.30"
		serial = "7f3c92b014d8003"
	case strings.Contains(lower, "warn") || strings.Contains(lower, "expiring") || strings.Contains(lower, "staging"):
		daysLeft = 18
		ip = "203.0.113.20"
		serial = "5d2e44a8c3f7002"
	}

	notAfter := checkedAt.Add(time.Duration(daysLeft)*24*time.Hour + 6*time.Hour)
	notBefore := notAfter.Add(-365 * 24 * time.Hour)
	sans := []string{host, "*." + parentDomain(host)}
	sort.Strings(sans)

	res.Subject = host
	res.Issuer = issuer
	res.NotBefore = &notBefore
	res.NotAfter = &notAfter
	res.DaysRemaining = DaysRemaining(notAfter, checkedAt)
	res.SANs = sans
	res.ResolvedIPs = []string{ip}
	res.TLSVersion = "TLS 1.3"
	res.CipherSuite = "TLS_AES_256_GCM_SHA384"
	res.Verified = true
	res.Health = ClassifyHealth(res.DaysRemaining, req.WarnDays, req.CriticalDays)
	if strings.TrimSpace(req.Path) != "" {
		res.HTTPStatus = http.StatusOK
	}

	rootNotBefore := checkedAt.Add(-5 * 365 * 24 * time.Hour)
	rootNotAfter := checkedAt.Add(10 * 365 * 24 * time.Hour)
	interNotBefore := checkedAt.Add(-2 * 365 * 24 * time.Hour)
	interNotAfter := checkedAt.Add(3 * 365 * 24 * time.Hour)

	res.Chain = []CertificateInfo{
		{
			Subject:            host,
			Issuer:             issuer,
			SerialNumber:       serial,
			NotBefore:          notBefore,
			NotAfter:           notAfter,
			DNSNames:           sans,
			IsCA:               false,
			SignatureAlgorithm: "SHA256-RSA",
			PublicKeyAlgorithm: "ECDSA",
			Version:            3,
		},
		{
			Subject:            issuer,
			Issuer:             "Railgrid Demo Root CA",
			SerialNumber:       "1b00c4f8a2e6000",
			NotBefore:          interNotBefore,
			NotAfter:           interNotAfter,
			IsCA:               true,
			SignatureAlgorithm: "SHA384-RSA",
			PublicKeyAlgorithm: "RSA",
			Version:            3,
		},
		{
			Subject:            "Railgrid Demo Root CA",
			Issuer:             "Railgrid Demo Root CA",
			SerialNumber:       "00a1b2c3d4e5001",
			NotBefore:          rootNotBefore,
			NotAfter:           rootNotAfter,
			IsCA:               true,
			SignatureAlgorithm: "SHA384-RSA",
			PublicKeyAlgorithm: "RSA",
			Version:            3,
		},
	}

	return res
}

func parentDomain(host string) string {
	parts := strings.Split(host, ".")
	if len(parts) <= 2 {
		return host
	}
	return strings.Join(parts[1:], ".")
}
