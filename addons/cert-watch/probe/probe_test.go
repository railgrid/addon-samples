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

package probe

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	certsv1alpha1 "github.com/railgrid/addon-samples/addons/cert-watch/apis/v1alpha1"
)

func testTLSConfigForServer() *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // test helper probing httptest.NewTLSServer self-signed cert
	}
}

func TestLiveProberAgainstTLSServer(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}

	prober := &LiveProber{
		DialTimeout: 5 * time.Second,
		HTTPTimeout: 5 * time.Second,
		TLSConfig:   testTLSConfigForServer(),
	}
	now := time.Now().UTC()
	res := prober.Probe(context.Background(), Request{
		Host:         host,
		Port:         port,
		Path:         "/healthz",
		ProbeMode:    certsv1alpha1.ProbeModeLive,
		WarnDays:     30,
		CriticalDays: 7,
		Now:          now,
	})

	if res.Error != "" {
		t.Fatalf("unexpected probe error: %s", res.Error)
	}
	if res.Health != certsv1alpha1.HealthHealthy {
		t.Fatalf("expected Healthy, got %s (days=%d)", res.Health, res.DaysRemaining)
	}
	if res.HTTPStatus != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", res.HTTPStatus)
	}
	if res.NotBefore == nil || res.NotAfter == nil {
		t.Fatalf("expected validity dates to be populated")
	}
	if len(res.Chain) == 0 {
		t.Fatalf("expected peer certificate chain to be captured")
	}
	if len(res.ResolvedIPs) == 0 || res.ResolvedIPs[0] != "127.0.0.1" {
		t.Fatalf("expected resolved IP 127.0.0.1, got %v", res.ResolvedIPs)
	}
	if len(res.SANs) == 0 {
		t.Fatalf("expected SANs to be populated from httptest certificate")
	}
	if res.TLSVersion == "" || res.CipherSuite == "" {
		t.Fatalf("expected TLS metadata, got version=%q cipher=%q", res.TLSVersion, res.CipherSuite)
	}
}

func TestLiveProberUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	prober := &LiveProber{DialTimeout: 2 * time.Second}
	res := prober.Probe(context.Background(), Request{
		Host:      "127.0.0.1",
		Port:      port,
		ProbeMode: certsv1alpha1.ProbeModeLive,
	})
	if res.Health != certsv1alpha1.HealthUnreachable {
		t.Fatalf("expected Unreachable, got %s", res.Health)
	}
	if res.Error == "" {
		t.Fatalf("expected error message for unreachable port")
	}
}

func TestClassifyHealthThresholds(t *testing.T) {
	tests := []struct {
		name     string
		days     int
		warn     int
		critical int
		want     certsv1alpha1.EndpointHealth
	}{
		{"above warn is healthy", 90, 30, 7, certsv1alpha1.HealthHealthy},
		{"just above warn is healthy", 31, 30, 7, certsv1alpha1.HealthHealthy},
		{"at warn is warning", 30, 30, 7, certsv1alpha1.HealthWarning},
		{"between thresholds is warning", 18, 30, 7, certsv1alpha1.HealthWarning},
		{"at critical is critical", 7, 30, 7, certsv1alpha1.HealthCritical},
		{"below critical is critical", 3, 30, 7, certsv1alpha1.HealthCritical},
		{"expired is critical", -5, 30, 7, certsv1alpha1.HealthCritical},
		{"tighter warn turns 18d healthy", 18, 14, 7, certsv1alpha1.HealthHealthy},
		{"stricter critical turns 18d critical", 18, 30, 21, certsv1alpha1.HealthCritical},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyHealth(tc.days, tc.warn, tc.critical); got != tc.want {
				t.Fatalf("ClassifyHealth(%d, %d, %d) = %s, want %s", tc.days, tc.warn, tc.critical, got, tc.want)
			}
		})
	}
}

func TestMockProberDeterministicScenarios(t *testing.T) {
	fixedNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	prober := &MockProber{Now: func() time.Time { return fixedNow }}

	healthy := prober.Probe(context.Background(), Request{Host: "api.example.com", Port: 443, Path: "/health", ProbeMode: certsv1alpha1.ProbeModeMock, WarnDays: 30, CriticalDays: 7})
	if healthy.Health != certsv1alpha1.HealthHealthy || healthy.DaysRemaining != 240 || healthy.HTTPStatus != http.StatusOK {
		t.Fatalf("unexpected healthy mock result: %+v", healthy)
	}
	if len(healthy.Chain) != 3 {
		t.Fatalf("expected 3 certs in mock chain, got %d", len(healthy.Chain))
	}

	warning := prober.Probe(context.Background(), Request{Host: "staging.example.com", Port: 443, ProbeMode: certsv1alpha1.ProbeModeMock, WarnDays: 30, CriticalDays: 7})
	if warning.Health != certsv1alpha1.HealthWarning || warning.DaysRemaining != 18 {
		t.Fatalf("unexpected warning mock result: %+v", warning)
	}

	critical := prober.Probe(context.Background(), Request{Host: "legacy.example.com", Port: 443, ProbeMode: certsv1alpha1.ProbeModeMock, WarnDays: 30, CriticalDays: 7})
	if critical.Health != certsv1alpha1.HealthCritical || critical.DaysRemaining != 3 {
		t.Fatalf("unexpected critical mock result: %+v", critical)
	}

	// Changing thresholds reclassifies deterministic mock expiry dynamically.
	reclassified := prober.Probe(context.Background(), Request{Host: "staging.example.com", Port: 443, ProbeMode: certsv1alpha1.ProbeModeMock, WarnDays: 14, CriticalDays: 7})
	if reclassified.Health != certsv1alpha1.HealthHealthy {
		t.Fatalf("expected 18d cert to become Healthy with warn=14, got %s", reclassified.Health)
	}

	unreachable := prober.Probe(context.Background(), Request{Host: "down.example.com", Port: 443, ProbeMode: certsv1alpha1.ProbeModeMock})
	if unreachable.Health != certsv1alpha1.HealthUnreachable || unreachable.Error == "" {
		t.Fatalf("unexpected unreachable mock result: %+v", unreachable)
	}
}

func TestMultiProberDispatch(t *testing.T) {
	mp := NewMultiProber()
	res := mp.Probe(context.Background(), Request{Host: "api.example.com", Port: 443, ProbeMode: certsv1alpha1.ProbeModeMock})
	if res.ProbeMode != certsv1alpha1.ProbeModeMock || res.Health != certsv1alpha1.HealthHealthy {
		t.Fatalf("expected mock dispatch, got %+v", res)
	}
}
