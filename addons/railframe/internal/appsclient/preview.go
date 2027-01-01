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

package appsclient

import (
	"context"
	"fmt"

	"k8s.io/client-go/rest"
)

// PreviewTarget holds both the optional private-preview access handoff URL
// and the actual development preview URL for Playwright navigation.
type PreviewTarget struct {
	PreviewURL string
	HandoffURL string
	IsPrivate  bool
}

// ResolvePreviewTarget authorizes development preview access for the add-on's
// browser and resolves both the preview URL and (for private previews) a
// one-time authenticated handoff URL via instances/access.
func ResolvePreviewTarget(ctx context.Context, cfg *rest.Config, projectName, fallbackPreviewURL string, previewPrivate bool) (*PreviewTarget, error) {
	auth, err := AuthorizeDevelopmentPreview(ctx, cfg, projectName)
	if err != nil {
		return nil, fmt.Errorf("authorizing development preview for %q: %w", projectName, err)
	}
	if !auth.Ready {
		msg := auth.Message
		if msg == "" {
			msg = auth.Reason
		}
		if msg == "" {
			msg = "preview is not ready"
		}
		return nil, fmt.Errorf("development preview for %q is not ready: %s", projectName, msg)
	}

	isPrivate := previewPrivate ||
		auth.DesiredAccess == "private" ||
		(auth.ObservedAccess != "" && auth.ObservedAccess != "public")

	previewURL := auth.PreviewURL
	if previewURL == "" {
		previewURL = fallbackPreviewURL
	}

	var handoffURL string
	if isPrivate && auth.Target.ResourceName != "" {
		handoffURL, err = AccessURL(ctx, cfg, auth.Target)
		if err != nil {
			return nil, fmt.Errorf("minting preview access URL for %q: %w", projectName, err)
		}
	}

	if previewURL == "" && handoffURL == "" && auth.Target.ResourceName != "" {
		u, err := AccessURL(ctx, cfg, auth.Target)
		if err != nil {
			return nil, err
		}
		previewURL = u
	}

	if previewURL == "" && handoffURL == "" {
		return nil, fmt.Errorf("no preview URL available for %q", projectName)
	}

	if previewURL == "" {
		previewURL = handoffURL
	}

	return &PreviewTarget{
		PreviewURL: previewURL,
		HandoffURL: handoffURL,
		IsPrivate:  isPrivate,
	}, nil
}

// ResolvePreviewTargetURL resolves a single navigable URL for callers that do not
// perform two-step private handoff navigation.
func ResolvePreviewTargetURL(ctx context.Context, cfg *rest.Config, projectName, fallbackPreviewURL string, previewPrivate bool) (string, error) {
	target, err := ResolvePreviewTarget(ctx, cfg, projectName, fallbackPreviewURL, previewPrivate)
	if err != nil {
		return "", err
	}
	if target.HandoffURL != "" {
		return target.HandoffURL, nil
	}
	return target.PreviewURL, nil
}

// SampleFrames returns up to count evenly spaced, monotonically increasing frame
// indices within [startFrame, endFrame].
func SampleFrames(startFrame, endFrame, count int) []int {
	if startFrame < 0 {
		startFrame = 0
	}
	if endFrame < startFrame {
		endFrame = startFrame
	}
	total := endFrame - startFrame + 1
	if count <= 0 {
		count = 1
	}
	if count >= total {
		out := make([]int, total)
		for i := 0; i < total; i++ {
			out[i] = startFrame + i
		}
		return out
	}
	if count == 1 {
		return []int{startFrame}
	}
	out := make([]int, 0, count)
	span := endFrame - startFrame
	for i := 0; i < count; i++ {
		f := startFrame + (i*span)/(count-1)
		if len(out) > 0 && f <= out[len(out)-1] {
			f = out[len(out)-1] + 1
		}
		if f > endFrame {
			f = endFrame
		}
		out = append(out, f)
	}
	return out
}
