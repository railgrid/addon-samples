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

package providers

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"

	obsv1alpha1 "github.com/railgrid/addon-samples/addons/observability/apis/v1alpha1"
)

// MockProvider serves realistic monitors and synthetic metrics/logs for demos
// and local development without external credentials.
type MockProvider struct {
	now func() time.Time
}

// NewMock constructs a MockProvider.
func NewMock() *MockProvider {
	return &MockProvider{now: time.Now}
}

func (m *MockProvider) Name() string { return obsv1alpha1.ProviderMock }

func (m *MockProvider) ListMonitors(_ context.Context) ([]Monitor, error) {
	now := m.now().UTC().Truncate(time.Second)
	return []Monitor{
		{
			MonitorID: "mon-api-5xx",
			Name:      "API Gateway 5xx Rate",
			State:     StateAlert,
			Service:   "api-gateway",
			Query:     `sum(rate(http_requests_total{status=~"5.."}[5m])) / sum(rate(http_requests_total[5m]))`,
			Message:   "5xx error ratio at 4.8% (threshold > 2.0%) across us-east ingress pods.",
			UpdatedAt: now.Add(-2 * time.Minute),
		},
		{
			MonitorID: "mon-payments-latency",
			Name:      "Payments DB p99 Latency",
			State:     StateAlert,
			Service:   "payments-db",
			Query:     `histogram_quantile(0.99, sum(rate(db_query_duration_seconds_bucket{service="payments"}[5m])) by (le))`,
			Message:   "p99 query latency reached 840ms on primary writer replica.",
			UpdatedAt: now.Add(-4 * time.Minute),
		},
		{
			MonitorID: "mon-checkout-lag",
			Name:      "Checkout Worker Queue Lag",
			State:     StateWarn,
			Service:   "checkout-worker",
			Query:     `max(kafka_consumergroup_lag{group="checkout-fulfillment"})`,
			Message:   "Consumer lag trending upward at 1,420 messages (warn > 1,000).",
			UpdatedAt: now.Add(-7 * time.Minute),
		},
		{
			MonitorID: "mon-auth-cpu",
			Name:      "Auth Service CPU Saturation",
			State:     StateWarn,
			Service:   "auth-service",
			Query:     `avg(rate(container_cpu_usage_seconds_total{service="auth"}[5m]))`,
			Message:   "Average CPU utilization at 78% during token refresh spike.",
			UpdatedAt: now.Add(-11 * time.Minute),
		},
		{
			MonitorID: "mon-ingest-health",
			Name:      "Queue Ingest Throughput",
			State:     StateOK,
			Service:   "queue-ingest",
			Query:     `sum(rate(ingest_events_total[5m]))`,
			Message:   "Steady at 12.4k events/sec with zero dropped batches.",
			UpdatedAt: now.Add(-1 * time.Minute),
		},
		{
			MonitorID: "mon-search-availability",
			Name:      "Search Index Availability",
			State:     StateOK,
			Service:   "search-index",
			Query:     `avg(up{job="search-index"})`,
			Message:   "All 6 shards healthy and serving queries under 35ms p95.",
			UpdatedAt: now.Add(-3 * time.Minute),
		},
	}, nil
}

func (m *MockProvider) Query(_ context.Context, req QueryRequest) (*QueryResult, error) {
	req, err := NormalizeQueryRequest(req)
	if err != nil {
		return nil, err
	}
	now := m.now().UTC().Truncate(time.Second)
	res := &QueryResult{
		Provider:     obsv1alpha1.ProviderMock,
		Kind:         req.Kind,
		Query:        req.Query,
		RangeMinutes: req.RangeMinutes,
	}

	h := fnv.New32a()
	_, _ = h.Write([]byte(req.Query))
	seed := float64(h.Sum32()%100) / 100.0

	if req.Kind == "metrics" {
		const samples = 12
		step := time.Duration(req.RangeMinutes) * time.Minute / samples
		if step < time.Second {
			step = time.Second
		}
		points := make([]QueryPoint, 0, samples)
		base := 18.0 + seed*65.0
		for i := samples - 1; i >= 0; i-- {
			ts := now.Add(-time.Duration(i) * step)
			wave := math.Sin(float64(i)*0.7+seed*6.28) * (4.0 + seed*12.0)
			val := math.Round((base+wave)*100) / 100
			if val < 0 {
				val = 0
			}
			points = append(points, QueryPoint{Timestamp: ts, Value: val})
		}
		res.Series = []QuerySeries{
			{
				Metric: "mock_series",
				Labels: map[string]string{"env": "prod", "query_hash": fmt.Sprintf("%x", h.Sum32())},
				Points: points,
			},
		}
		res.Summary = fmt.Sprintf("Returned %d synthetic metric points over the last %d minutes.", len(points), req.RangeMinutes)
		return res, nil
	}

	svc := inferService(req.Query)
	entries := []LogEntry{
		{Timestamp: now.Add(-1 * time.Minute), Level: "ERROR", Service: svc, Message: fmt.Sprintf("upstream timeout while evaluating %q (retry 2/3)", req.Query)},
		{Timestamp: now.Add(-3 * time.Minute), Level: "WARN", Service: svc, Message: "connection pool at 84% capacity; queuing incoming requests"},
		{Timestamp: now.Add(-5 * time.Minute), Level: "INFO", Service: svc, Message: "circuit breaker transitioned half-open -> open for replica-2"},
		{Timestamp: now.Add(-9 * time.Minute), Level: "WARN", Service: svc, Message: "slow query detected (812ms) on shard primary"},
		{Timestamp: now.Add(-14 * time.Minute), Level: "INFO", Service: svc, Message: "health check passed after pod rollout"},
	}
	res.Logs = entries
	res.Summary = fmt.Sprintf("Returned %d synthetic log entries matching %q over the last %d minutes.", len(entries), req.Query, req.RangeMinutes)
	return res, nil
}

func inferService(q string) string {
	lower := strings.ToLower(q)
	for _, candidate := range []string{"api-gateway", "payments-db", "checkout-worker", "auth-service", "queue-ingest", "search-index"} {
		if strings.Contains(lower, candidate) || strings.Contains(lower, strings.Split(candidate, "-")[0]) {
			return candidate
		}
	}
	return "api-gateway"
}
