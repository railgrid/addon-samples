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

// Package controllers implements watch-driven reconcilers for TelemetrySource
// and SilenceRequest across every bound workspace.
package controllers

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/railgrid/addon-samples/addons/observability/providers"
)

// OwnerLabelKey and OwnerLabelValue scope core secrets claims.
const (
	OwnerLabelKey   = "railgrid.ai/owner"
	OwnerLabelValue = "observability"
	// DefaultSecretNamespace is the namespace where provider Secrets live.
	DefaultSecretNamespace = "default"
)

// ReadCredentials loads provider credentials from default/<secretRef>. Only
// secrets carrying railgrid.ai/owner=observability are accessible via the
// add-on's permission claim; values are never logged.
func ReadCredentials(ctx context.Context, kube client.Client, secretRef string) (providers.Credentials, error) {
	ref := strings.TrimSpace(secretRef)
	if ref == "" {
		return providers.Credentials{}, nil
	}
	var secret corev1.Secret
	if err := kube.Get(ctx, types.NamespacedName{Namespace: DefaultSecretNamespace, Name: ref}, &secret); err != nil {
		return providers.Credentials{}, fmt.Errorf("read secret %s/%s: %w", DefaultSecretNamespace, ref, err)
	}
	if secret.Labels[OwnerLabelKey] != OwnerLabelValue {
		return providers.Credentials{}, fmt.Errorf("secret %s/%s must carry label %s=%s", DefaultSecretNamespace, ref, OwnerLabelKey, OwnerLabelValue)
	}
	return providers.Credentials{
		APIKey: firstNonEmpty(secret.Data, "apiKey", "api_key", "DD_API_KEY"),
		AppKey: firstNonEmpty(secret.Data, "appKey", "app_key", "DD_APPLICATION_KEY"),
		Token:  firstNonEmpty(secret.Data, "token", "bearerToken", "PROMETHEUS_TOKEN"),
	}, nil
}

func firstNonEmpty(data map[string][]byte, keys ...string) string {
	for _, k := range keys {
		if raw, ok := data[k]; ok {
			if val := strings.TrimSpace(string(raw)); val != "" {
				return val
			}
		}
	}
	return ""
}
