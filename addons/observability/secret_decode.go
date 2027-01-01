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

package main

import (
	"encoding/base64"
	"strings"
)

func pickBase64(data map[string]string, keys ...string) string {
	for _, k := range keys {
		raw, ok := data[k]
		if !ok || raw == "" {
			continue
		}
		if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil {
			if val := strings.TrimSpace(string(decoded)); val != "" {
				return val
			}
		}
	}
	return ""
}
