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

// Package render connects to the workspace's headless Playwright MCP browser
// instance to inspect Railframe composition manifests and deterministically
// capture individual or batch video frames.
package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"k8s.io/client-go/rest"

	railframev1alpha1 "github.com/railgrid/addon-samples/addons/railframe/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/railframe/internal/appsclient"
)

// FrameResult is one captured video frame image.
type FrameResult struct {
	Frame     int
	Width     int
	Height    int
	MediaType string
	Data      []byte
}

// AudioTrackManifest describes a declarative <Audio> / <AudioTrack> / <Video> audio stream registered by a composition.
type AudioTrackManifest struct {
	ID               string    `json:"id"`
	Src              string    `json:"src"`
	StartFrame       int       `json:"startFrame"`
	StartFrom        int       `json:"startFrom"`
	EndAt            int       `json:"endAt,omitempty"`
	DurationInFrames int       `json:"durationInFrames,omitempty"`
	Volume           float64   `json:"volume"`
	VolumeSamples    []float64 `json:"volumeSamples,omitempty"`
	PlaybackRate     float64   `json:"playbackRate,omitempty"`
	Loop             bool      `json:"loop,omitempty"`
	Name             string    `json:"name,omitempty"`
}

// SequenceMarker describes a <Sequence> range registered by the active composition.
type SequenceMarker struct {
	Name             string `json:"name,omitempty"`
	From             int    `json:"from"`
	DurationInFrames int    `json:"durationInFrames,omitempty"`
}

// Manifest describes the compositions registered in a Railframe project's Root.tsx.
type Manifest struct {
	Compositions        []railframev1alpha1.CompositionSummary `json:"compositions"`
	ActiveCompositionID string                                 `json:"activeCompositionId"`
	Frame               int                                    `json:"frame"`
	AudioTracks         []AudioTrackManifest                   `json:"audioTracks,omitempty"`
	Sequences           []SequenceMarker                       `json:"sequences,omitempty"`
}

// Renderer captures composition manifests and deterministic frames from a running
// Railframe app preview.
type Renderer interface {
	InspectManifest(ctx context.Context, cfg *rest.Config, browserInstance string, target appsclient.PreviewTarget) (*Manifest, error)
	CaptureFrame(ctx context.Context, cfg *rest.Config, browserInstance string, target appsclient.PreviewTarget, compositionID string, frame int, propsJSON string, width, height int, format string) (*FrameResult, error)
	CaptureFrames(ctx context.Context, cfg *rest.Config, browserInstance string, target appsclient.PreviewTarget, compositionID string, frames []int, propsJSON string, width, height int, format string, onManifest func(*Manifest) error, onFrame func(FrameResult) error) error
}

// PlaywrightMCPRenderer drives a headless Playwright MCP browser instance over
// the infrastructure instances/proxy endpoint, serializing captures per workspace.
type PlaywrightMCPRenderer struct {
	locks sync.Map // workspaceHost -> chan struct{}
}

// NewPlaywrightMCPRenderer creates a Renderer backed by Playwright MCP.
func NewPlaywrightMCPRenderer() *PlaywrightMCPRenderer {
	return &PlaywrightMCPRenderer{}
}

func (r *PlaywrightMCPRenderer) acquireWorkspaceLock(ctx context.Context, cfg *rest.Config) (func(), error) {
	key := strings.TrimSuffix(cfg.Host, "/")
	ch := make(chan struct{}, 1)
	actual, _ := r.locks.LoadOrStore(key, ch)
	sem := actual.(chan struct{})
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (r *PlaywrightMCPRenderer) openSession(ctx context.Context, cfg *rest.Config, browserInstance string) (*mcp.ClientSession, error) {
	// Shallow-copy cfg with Timeout=0 so the standalone SSE GET stream is never
	// cut off by a per-request client timeout.
	cfgCopy := *cfg
	cfgCopy.Timeout = 0
	httpClient, err := rest.HTTPClientFor(&cfgCopy)
	if err != nil {
		return nil, fmt.Errorf("building kubernetes http client: %w", err)
	}
	endpoint := appsclient.BrowserMCPEndpoint(cfg, browserInstance)
	// Keep Capabilities empty (no roots) so Playwright MCP won't stall on roots/list,
	// while leaving standalone SSE enabled so the SDK responds to Playwright MCP's
	// periodic server->client JSON-RPC pings (~every 3.5s) and keeps the session alive.
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "railframe",
		Version: "v1",
	}, &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{},
	})
	transport := &mcp.StreamableClientTransport{
		Endpoint:   endpoint,
		HTTPClient: httpClient,
	}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("connecting to browser MCP %q: %w", browserInstance, err)
	}
	return session, nil
}

// InspectManifest opens target in Playwright (?railframeRender=1) and reads
// window.__railframeGetManifest() / window.__RAILFRAME__.getManifest().
func (r *PlaywrightMCPRenderer) InspectManifest(ctx context.Context, cfg *rest.Config, browserInstance string, target appsclient.PreviewTarget) (*Manifest, error) {
	unlock, err := r.acquireWorkspaceLock(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()

	session, err := r.openSession(ctx, cfg, browserInstance)
	if err != nil {
		return nil, err
	}
	defer func() { _ = session.Close() }()

	if err := navigateAndWaitReady(ctx, session, target, "", ""); err != nil {
		return nil, err
	}

	raw, err := evalExpr(ctx, session, `() => JSON.stringify(window.__railframeGetManifest ? window.__railframeGetManifest() : window.__RAILFRAME__.getManifest())`)
	if err != nil {
		return nil, fmt.Errorf("reading railframe manifest: %w", err)
	}
	manifest, err := decodeManifest(raw)
	if err != nil {
		return nil, err
	}
	enrichManifestTimeline(ctx, session, manifest)
	return manifest, nil
}

func toSequenceSummaries(markers []SequenceMarker) []railframev1alpha1.SequenceMarkerSummary {
	if len(markers) == 0 {
		return nil
	}
	out := make([]railframev1alpha1.SequenceMarkerSummary, 0, len(markers))
	for _, m := range markers {
		out = append(out, railframev1alpha1.SequenceMarkerSummary{
			Name:             m.Name,
			From:             m.From,
			DurationInFrames: m.DurationInFrames,
		})
	}
	return out
}

func toAudioTrackSummaries(tracks []AudioTrackManifest) []railframev1alpha1.AudioTrackSummary {
	if len(tracks) == 0 {
		return nil
	}
	out := make([]railframev1alpha1.AudioTrackSummary, 0, len(tracks))
	for _, t := range tracks {
		volPct := int(math.Round(t.Volume * 100))
		if volPct < 0 {
			volPct = 0
		}
		ratePct := 100
		if t.PlaybackRate > 0 {
			ratePct = int(math.Round(t.PlaybackRate * 100))
		}
		out = append(out, railframev1alpha1.AudioTrackSummary{
			ID:               t.ID,
			Src:              t.Src,
			Name:             t.Name,
			StartFrame:       t.StartFrame,
			StartFrom:        t.StartFrom,
			EndAt:            t.EndAt,
			DurationInFrames: t.DurationInFrames,
			VolumePercent:    volPct,
			PlaybackRatePct:  ratePct,
			Loop:             t.Loop,
		})
	}
	return out
}

// enrichManifestTimeline probes up to 6 compositions (and up to 3 sequence
// entry frames per composition) so VideoProject.status.compositions persists
// sequences and <Audio> tracks for immediate timeline display on Studio mount.
func enrichManifestTimeline(ctx context.Context, session *mcp.ClientSession, manifest *Manifest) {
	if manifest == nil || len(manifest.Compositions) == 0 {
		return
	}
	initialComp := manifest.ActiveCompositionID
	probeLimit := len(manifest.Compositions)
	if probeLimit > 6 {
		probeLimit = 6
	}
	for i := 0; i < probeLimit; i++ {
		comp := &manifest.Compositions[i]
		compManifest := manifest
		if comp.ID != manifest.ActiveCompositionID {
			compLiteral, _ := json.Marshal(comp.ID)
			selectExpr := fmt.Sprintf(`async () => {
				const m = await window.__RAILFRAME__.selectComposition(%s, "");
				return JSON.stringify(m);
			}`, string(compLiteral))
			if raw, err := evalExpr(ctx, session, selectExpr); err == nil {
				if decoded, decErr := decodeManifest(raw); decErr == nil {
					compManifest = decoded
				}
			}
		}

		// Seek up to 12 distinct post-zero sequence entry frames so <Audio>
		// mounted inside later <Sequence> blocks is also discovered.
		seenFrames := map[int]bool{0: true}
		seeksDone := 0
		for _, seq := range compManifest.Sequences {
			if ctx.Err() != nil || seeksDone >= 12 {
				break
			}
			if seq.From <= 0 || seenFrames[seq.From] {
				continue
			}
			seenFrames[seq.From] = true
			seeksDone++
			seekExpr := fmt.Sprintf(`async () => {
				if (window.__railframeSeek) return JSON.stringify(await window.__railframeSeek(%d));
				return JSON.stringify(await window.__RAILFRAME__.seek(%d));
			}`, seq.From, seq.From)
			_, _ = evalExpr(ctx, session, seekExpr)
		}
		if seeksDone > 0 {
			if raw, err := evalExpr(ctx, session, `() => JSON.stringify(window.__railframeGetManifest ? window.__railframeGetManifest() : window.__RAILFRAME__.getManifest())`); err == nil {
				if decoded, decErr := decodeManifest(raw); decErr == nil {
					compManifest = decoded
				}
			}
		}

		comp.Sequences = toSequenceSummaries(compManifest.Sequences)
		comp.AudioTracks = toAudioTrackSummaries(compManifest.AudioTracks)
		if comp.ID == initialComp {
			manifest.Sequences = compManifest.Sequences
			manifest.AudioTracks = compManifest.AudioTracks
		}
	}
}

func decodeManifest(raw string) (*Manifest, error) {
	type rawComp struct {
		ID               string          `json:"id"`
		Title            string          `json:"title,omitempty"`
		Kind             string          `json:"kind,omitempty"`
		Folder           string          `json:"folder,omitempty"`
		FPS              int             `json:"fps"`
		Width            int             `json:"width"`
		Height           int             `json:"height"`
		DurationInFrames int             `json:"durationInFrames"`
		DefaultPropsJSON string          `json:"defaultPropsJson,omitempty"`
		DefaultProps     json.RawMessage `json:"defaultProps,omitempty"`
	}
	var wire struct {
		Compositions        []rawComp            `json:"compositions"`
		ActiveCompositionID string               `json:"activeCompositionId"`
		Frame               int                  `json:"frame"`
		AudioTracks         []AudioTrackManifest `json:"audioTracks,omitempty"`
		Sequences           []SequenceMarker     `json:"sequences,omitempty"`
	}
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return nil, fmt.Errorf("decoding railframe manifest: %w", err)
	}
	manifest := &Manifest{
		Compositions:        make([]railframev1alpha1.CompositionSummary, 0, len(wire.Compositions)),
		ActiveCompositionID: wire.ActiveCompositionID,
		Frame:               wire.Frame,
		AudioTracks:         wire.AudioTracks,
		Sequences:           wire.Sequences,
	}
	for _, c := range wire.Compositions {
		propsJSON := c.DefaultPropsJSON
		if propsJSON == "" && len(c.DefaultProps) > 0 && string(c.DefaultProps) != "null" {
			propsJSON = string(c.DefaultProps)
		}
		manifest.Compositions = append(manifest.Compositions, railframev1alpha1.CompositionSummary{
			ID:               c.ID,
			Title:            c.Title,
			Kind:             c.Kind,
			Folder:           c.Folder,
			FPS:              c.FPS,
			Width:            c.Width,
			Height:           c.Height,
			DurationInFrames: c.DurationInFrames,
			DefaultPropsJSON: propsJSON,
		})
	}
	return manifest, nil
}

// CaptureFrame navigates to target, selects composition + props, seeks frame,
// resizes the viewport to width×height, and returns a single screenshot.
func (r *PlaywrightMCPRenderer) CaptureFrame(
	ctx context.Context,
	cfg *rest.Config,
	browserInstance string,
	target appsclient.PreviewTarget,
	compositionID string,
	frame int,
	propsJSON string,
	width, height int,
	format string,
) (*FrameResult, error) {
	var out *FrameResult
	err := r.CaptureFrames(ctx, cfg, browserInstance, target, compositionID, []int{frame}, propsJSON, width, height, format, nil, func(res FrameResult) error {
		out = &res
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("no frame captured")
	}
	return out, nil
}

// FinalManifestRenderer is an optional interface implemented by renderers that
// can re-read the cumulative audio/sequence manifest after stepping all frames
// (so <Sequence><Audio> tracks mounted mid-composition are captured too).
type FinalManifestRenderer interface {
	CaptureFramesWithCompletion(
		ctx context.Context,
		cfg *rest.Config,
		browserInstance string,
		target appsclient.PreviewTarget,
		compositionID string,
		frames []int,
		propsJSON string,
		width, height int,
		format string,
		onManifest func(*Manifest) error,
		onFrame func(FrameResult) error,
		onComplete func(*Manifest) error,
	) error
}

// CaptureFrames opens one Playwright session, performs private handoff if needed,
// opens ?railframeRender=1, selects composition + props, emits the active
// manifest (including audioTracks & sequences), seeks through every requested
// frame in order, and invokes onFrame for each screenshot.
func (r *PlaywrightMCPRenderer) CaptureFrames(
	ctx context.Context,
	cfg *rest.Config,
	browserInstance string,
	target appsclient.PreviewTarget,
	compositionID string,
	frames []int,
	propsJSON string,
	width, height int,
	format string,
	onManifest func(*Manifest) error,
	onFrame func(FrameResult) error,
) error {
	return r.CaptureFramesWithCompletion(ctx, cfg, browserInstance, target, compositionID, frames, propsJSON, width, height, format, onManifest, onFrame, nil)
}

// CaptureFramesWithCompletion behaves like CaptureFrames and also invokes
// onComplete with the final cumulative manifest read after all frames settle.
func (r *PlaywrightMCPRenderer) CaptureFramesWithCompletion(
	ctx context.Context,
	cfg *rest.Config,
	browserInstance string,
	target appsclient.PreviewTarget,
	compositionID string,
	frames []int,
	propsJSON string,
	width, height int,
	format string,
	onManifest func(*Manifest) error,
	onFrame func(FrameResult) error,
	onComplete func(*Manifest) error,
) error {
	if len(frames) == 0 {
		return errors.New("at least one frame is required")
	}
	if format == "" {
		format = "jpeg"
	}
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 720
	}

	unlock, err := r.acquireWorkspaceLock(ctx, cfg)
	if err != nil {
		return err
	}
	defer unlock()

	session, err := r.openSession(ctx, cfg, browserInstance)
	if err != nil {
		return err
	}
	defer func() { _ = session.Close() }()

	if _, err := callMCPTool(ctx, session, "browser_resize", map[string]any{
		"width":  width,
		"height": height,
	}); err != nil {
		return fmt.Errorf("resizing browser to %dx%d: %w", width, height, err)
	}

	if err := navigateAndWaitReady(ctx, session, target, compositionID, propsJSON); err != nil {
		return err
	}

	if _, err := evalExpr(ctx, session, `async () => { await window.__RAILFRAME__.setCaptureMode(true); return true; }`); err != nil {
		return fmt.Errorf("enabling capture mode: %w", err)
	}

	var activeManifest *Manifest
	if compositionID != "" || propsJSON != "" {
		compLiteral, _ := json.Marshal(compositionID)
		propsLiteral, _ := json.Marshal(propsJSON)
		selectExpr := fmt.Sprintf(`async () => {
			const m = await window.__RAILFRAME__.selectComposition(%s, %s);
			return JSON.stringify(m);
		}`, string(compLiteral), string(propsLiteral))
		manifestRaw, err := evalExpr(ctx, session, selectExpr)
		if err != nil {
			return fmt.Errorf("selecting composition %q: %w", compositionID, err)
		}
		if decoded, err := decodeManifest(manifestRaw); err == nil {
			activeManifest = decoded
			for _, c := range decoded.Compositions {
				if c.ID == decoded.ActiveCompositionID && c.Width > 0 && c.Height > 0 {
					if c.Width != width || c.Height != height {
						width = c.Width
						height = c.Height
						_, _ = callMCPTool(ctx, session, "browser_resize", map[string]any{
							"width":  width,
							"height": height,
						})
					}
					break
				}
			}
		}
	}

	if activeManifest == nil {
		if raw, err := evalExpr(ctx, session, `() => JSON.stringify(window.__railframeGetManifest ? window.__railframeGetManifest() : window.__RAILFRAME__.getManifest())`); err == nil {
			if decoded, decErr := decodeManifest(raw); decErr == nil {
				activeManifest = decoded
			}
		}
	}

	if onManifest != nil && activeManifest != nil {
		if err := onManifest(activeManifest); err != nil {
			return err
		}
	}

	for _, f := range frames {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		seekExpr := fmt.Sprintf(`async () => {
			const info = window.__railframeSeek ? await window.__railframeSeek(%d) : await window.__RAILFRAME__.seek(%d);
			return JSON.stringify(info);
		}`, f, f)
		if _, err := evalExpr(ctx, session, seekExpr); err != nil {
			return fmt.Errorf("seeking frame %d: %w", f, err)
		}

		res, err := callMCPTool(ctx, session, "browser_take_screenshot", map[string]any{
			"type": format,
		})
		if err != nil {
			return fmt.Errorf("taking screenshot for frame %d: %w", f, err)
		}
		imgData, mimeType, err := extractImage(res, format)
		if err != nil {
			return fmt.Errorf("reading screenshot for frame %d: %w", f, err)
		}
		if err := onFrame(FrameResult{
			Frame:     f,
			Width:     width,
			Height:    height,
			MediaType: mimeType,
			Data:      imgData,
		}); err != nil {
			return err
		}
	}

	if onComplete != nil {
		finalManifest := activeManifest
		if raw, err := evalExpr(ctx, session, `() => JSON.stringify(window.__railframeGetManifest ? window.__railframeGetManifest() : window.__RAILFRAME__.getManifest())`); err == nil {
			if decoded, decErr := decodeManifest(raw); decErr == nil {
				finalManifest = decoded
			}
		}
		if err := onComplete(finalManifest); err != nil {
			return err
		}
	}
	return nil
}

// appendRenderParams builds the preview render URL without embedding props in
// the query string: selectComposition(compositionID, propsJSON) passes props
// via JS after load so arbitrary or multi-line JSON never breaks URL/auth hops.
func appendRenderParams(rawURL, compositionID, _ string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	if u.Path == "" {
		u.Path = "/"
	}
	q := u.Query()
	q.Set("railframeRender", "1")
	if compositionID != "" {
		q.Set("composition", compositionID)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func navigateAndWaitReady(ctx context.Context, session *mcp.ClientSession, target appsclient.PreviewTarget, compositionID, propsJSON string) error {
	// Step 1: If private preview, visit one-time handoffURL first so Chromium
	// receives and persists the preview access-gate session cookie.
	if target.HandoffURL != "" && target.HandoffURL != target.PreviewURL {
		if _, err := callMCPTool(ctx, session, "browser_navigate", map[string]any{
			"url": target.HandoffURL,
		}); err != nil {
			return fmt.Errorf("navigating to preview handoff %s: %w", target.HandoffURL, err)
		}
	}

	destURL := target.PreviewURL
	if destURL == "" {
		destURL = target.HandoffURL
	}
	if target.PreviewURL != "" && target.PreviewURL != target.HandoffURL {
		destURL = appendRenderParams(target.PreviewURL, compositionID, propsJSON)
	}

	if _, err := callMCPTool(ctx, session, "browser_navigate", map[string]any{
		"url": destURL,
	}); err != nil {
		return fmt.Errorf("navigating to %s: %w", destURL, err)
	}

	deadline := time.Now().Add(20 * time.Second)
	for {
		raw, err := evalExpr(ctx, session, `() => Boolean((window.__RAILFRAME__ && window.__RAILFRAME__.ready) || typeof window.__railframeSeek === "function")`)
		if err == nil && strings.TrimSpace(raw) == "true" {
			return nil
		}
		if err != nil {
			lower := strings.ToLower(err.Error())
			if strings.Contains(lower, "session not found") ||
				strings.Contains(lower, "connection closed") ||
				strings.Contains(lower, "client is closing") {
				return fmt.Errorf("browser MCP session dropped while waiting for window.__RAILFRAME__ at %s: %w", destURL, err)
			}
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("timed out waiting for window.__RAILFRAME__ at %s: %w", destURL, err)
			}
			return fmt.Errorf("timed out waiting for window.__RAILFRAME__ at %s", destURL)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func callMCPTool(ctx context.Context, session *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, error) {
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		return nil, err
	}
	if res.IsError {
		return nil, fmt.Errorf("tool %s error: %s", name, extractAllText(res))
	}
	return res, nil
}

func evalExpr(ctx context.Context, session *mcp.ClientSession, fn string) (string, error) {
	res, err := callMCPTool(ctx, session, "browser_evaluate", map[string]any{
		"function": fn,
	})
	if err != nil {
		return "", err
	}
	return ParseEvaluateResult(extractAllText(res)), nil
}

func extractAllText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func extractImage(res *mcp.CallToolResult, format string) ([]byte, string, error) {
	if res == nil {
		return nil, "", errors.New("empty screenshot response")
	}
	for _, c := range res.Content {
		if ic, ok := c.(*mcp.ImageContent); ok && len(ic.Data) > 0 {
			mt := ic.MIMEType
			if mt == "" {
				if format == "png" {
					mt = "image/png"
				} else {
					mt = "image/jpeg"
				}
			}
			return ic.Data, mt, nil
		}
	}
	return nil, "", fmt.Errorf("no image content returned (text: %s)", extractAllText(res))
}

// ParseEvaluateResult extracts the value from Playwright MCP's markdown response
// ("### Result\n<json-or-value>\n...") and unquotes JSON string literals.
func ParseEvaluateResult(text string) string {
	trimmed := strings.TrimSpace(text)
	if idx := strings.Index(trimmed, "### Result"); idx >= 0 {
		rest := trimmed[idx+len("### Result"):]
		rest = strings.TrimLeft(rest, "\r\n ")
		if nextSec := strings.Index(rest, "\n### "); nextSec >= 0 {
			rest = rest[:nextSec]
		}
		trimmed = strings.TrimSpace(rest)
	}
	if strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		var unquoted string
		if err := json.Unmarshal([]byte(trimmed), &unquoted); err == nil {
			return unquoted
		}
	}
	return trimmed
}
