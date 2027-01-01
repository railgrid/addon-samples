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

// Package appsclient wraps cross-addon calls to apps.ai.railgrid.ai and
// infrastructure.railgrid.ai using the Railgrid SDK's verbcall and dynamic client.
package appsclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"

	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	railframev1alpha1 "github.com/railgrid/addon-samples/addons/railframe/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/railframe/scaffold"
)

const (
	AppsGroup    = "apps.ai.railgrid.ai"
	AppsVersion  = "v1alpha1"
	InfraGroup   = "infrastructure.railgrid.ai"
	InfraVersion = "v1alpha1"

	DefaultBrowserName = "railframe-browser"
	SharedBrowserName  = "apps-browser"

	longVerbTimeout = 90 * time.Second
	maxVerbResponse = 8 << 20
)

var (
	StudiosGVR   = schema.GroupVersionResource{Group: AppsGroup, Version: AppsVersion, Resource: "studios"}
	ProjectsGVR  = schema.GroupVersionResource{Group: AppsGroup, Version: AppsVersion, Resource: "projects"}
	InstancesGVR = schema.GroupVersionResource{Group: InfraGroup, Version: InfraVersion, Resource: "instances"}

	ErrBrowserProvisioning = errors.New("browser instance is still provisioning")
)

// ProjectInfo summarizes an apps.ai.railgrid.ai Project status.
type ProjectInfo struct {
	Name           string
	DisplayName    string
	Template       string
	Phase          string
	PreviewURL     string
	PreviewPrivate bool
	SourceRevision int64
	Labels         map[string]string
}

// TargetRef identifies the target KRM resource for preview access handoff.
type TargetRef struct {
	APIVersion   string `json:"apiVersion"`
	Resource     string `json:"resource"`
	ResourceName string `json:"resourceName"`
}

// AuthorizePreviewResponse is returned by projects/authorize-development-preview.
type AuthorizePreviewResponse struct {
	Target          TargetRef `json:"target"`
	Ready           bool      `json:"ready"`
	PreviewURL      string    `json:"previewUrl"`
	Message         string    `json:"message"`
	Reason          string    `json:"reason"`
	DesiredAccess   string    `json:"desiredAccess"`
	ObservedAccess  string    `json:"observedAccess"`
	AccessConverged bool      `json:"accessConverged"`
}

// callVerbEnvelope invokes a Railgrid add-on verb via verbcall.Do so calls like
// studios/create-project (up to 45s) or large files-upload batches are not cut
// off by verbcall.Call's fixed 30s timeout and 1 MiB response cap.
func callVerbEnvelope(ctx context.Context, cfg *rest.Config, gvr schema.GroupVersionResource, name, verb string, input any, out any) error {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, longVerbTimeout)
		defer cancel()
	}

	payload, err := json.Marshal(map[string]any{"input": input})
	if err != nil {
		return fmt.Errorf("marshaling input for %s/%s: %w", gvr.Resource, verb, err)
	}

	resp, err := verbcall.Do(ctx, cfg, gvr, name, verb, verbcall.Request{
		Method:      http.MethodPost,
		ContentType: "application/json",
		Body:        bytes.NewReader(payload),
	})
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxVerbResponse))
	if err != nil {
		return fmt.Errorf("reading %s/%s response: %w", gvr.Resource, verb, err)
	}

	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if len(bytes.TrimSpace(body)) > 0 {
		_ = json.Unmarshal(body, &env)
	}

	if env.Error != nil {
		msg := env.Error.Message
		if msg == "" {
			msg = env.Error.Code
		}
		return fmt.Errorf("%s/%s error (%d): %s", gvr.Resource, verb, resp.StatusCode, msg)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		return fmt.Errorf("%s/%s returned %d: %s", gvr.Resource, verb, resp.StatusCode, msg)
	}
	if out != nil && len(env.Result) > 0 && string(env.Result) != "null" {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("decoding %s/%s result: %w", gvr.Resource, verb, err)
		}
	}
	return nil
}

// GetProject reads an apps Project and extracts its development preview URL and sharing mode.
func GetProject(ctx context.Context, dyn dynamic.Interface, name string) (*ProjectInfo, error) {
	obj, err := dyn.Resource(ProjectsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return parseProject(obj), nil
}

func parseProject(obj *unstructured.Unstructured) *ProjectInfo {
	info := &ProjectInfo{
		Name:           obj.GetName(),
		PreviewPrivate: true,
		Labels:         obj.GetLabels(),
	}
	info.DisplayName, _, _ = unstructured.NestedString(obj.Object, "spec", "displayName")
	info.Template, _, _ = unstructured.NestedString(obj.Object, "spec", "templateName")
	if info.Template == "" {
		info.Template, _, _ = unstructured.NestedString(obj.Object, "spec", "template")
	}
	if info.Template == "" {
		info.Template, _, _ = unstructured.NestedString(obj.Object, "status", "template")
	}
	info.Phase, _, _ = unstructured.NestedString(obj.Object, "status", "phase")
	info.SourceRevision, _, _ = unstructured.NestedInt64(obj.Object, "status", "sourceRevision")

	if mode, ok, _ := unstructured.NestedString(obj.Object, "spec", "sharing", "preview", "mode"); ok && mode != "" {
		info.PreviewPrivate = mode != "public"
	} else if mode, ok, _ := unstructured.NestedString(obj.Object, "status", "sharing", "preview", "mode"); ok && mode != "" {
		info.PreviewPrivate = mode != "public"
	}

	envs, ok, _ := unstructured.NestedSlice(obj.Object, "status", "environments")
	if ok {
		for _, rawEnv := range envs {
			env, ok := rawEnv.(map[string]any)
			if !ok {
				continue
			}
			envName, _ := env["name"].(string)
			if envName != "development" && info.PreviewURL != "" {
				continue
			}
			if u, _ := env["url"].(string); u != "" {
				info.PreviewURL = u
			}
			if info.PreviewURL == "" {
				if bindings, ok := env["bindings"].([]any); ok {
					for _, rawB := range bindings {
						b, ok := rawB.(map[string]any)
						if !ok {
							continue
						}
						if u, _ := b["url"].(string); u != "" {
							info.PreviewURL = u
							break
						}
					}
				}
			}
			if envName == "development" && info.PreviewURL != "" {
				break
			}
		}
	}
	return info
}

// EnsureStudio ensures the workspace's singleton apps Studio ("studio") exists
// before invoking studios/create-project. It is safe to call repeatedly.
func EnsureStudio(ctx context.Context, dyn dynamic.Interface) error {
	_, err := dyn.Resource(StudiosGVR).Get(ctx, "studio", metav1.GetOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return fmt.Errorf("get Studio %q: %w", "studio", err)
	}
	obj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": AppsGroup + "/" + AppsVersion,
			"kind":       "Studio",
			"metadata": map[string]any{
				"name": "studio",
			},
		},
	}
	if _, err := dyn.Resource(StudiosGVR).Create(ctx, obj, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create Studio %q: %w", "studio", err)
	}
	return nil
}

// CreateProject provisions a new simple-webapp project via apps studios/create-project
// using verbcall.Do so creation waits up to 90s instead of hitting verbcall.Call's 30s limit.
func CreateProject(ctx context.Context, dyn dynamic.Interface, cfg *rest.Config, name, displayName, description string) error {
	studioName := "studio"
	if list, err := dyn.Resource(StudiosGVR).List(ctx, metav1.ListOptions{}); err == nil && len(list.Items) > 0 {
		studioName = list.Items[0].GetName()
	} else if err := EnsureStudio(ctx, dyn); err != nil {
		return err
	}
	input := map[string]any{
		"name":           name,
		"displayName":    displayName,
		"description":    description,
		"templateName":   "simple-webapp",
		"repositoryMode": "auto",
	}
	return callVerbEnvelope(ctx, cfg, StudiosGVR, studioName, "create-project", input, nil)
}

// LabelProjectVideoProject sets railframe.samples.railgrid.ai/video-project=<videoProjectName> on
// the backing apps Project so users and tooling can trace the 1-to-1 link.
func LabelProjectVideoProject(ctx context.Context, dyn dynamic.Interface, projectName, videoProjectName string) error {
	if projectName == "" || videoProjectName == "" {
		return nil
	}
	patchPayload, err := json.Marshal(map[string]any{
		"metadata": map[string]any{
			"labels": map[string]string{
				railframev1alpha1.VideoProjectLabel: videoProjectName,
			},
		},
	})
	if err != nil {
		return err
	}
	_, err = dyn.Resource(ProjectsGVR).Patch(ctx, projectName, types.MergePatchType, patchPayload, metav1.PatchOptions{})
	return err
}

// SetProjectPreviewMode updates spec.sharing.preview.mode ("public" or "private")
// on the backing apps.ai.railgrid.ai Project so embedded Live Studio iframes can
// connect cleanly across browsers or remain restricted to signed-in sessions.
func SetProjectPreviewMode(ctx context.Context, dyn dynamic.Interface, projectName, mode string) error {
	if projectName == "" {
		return errors.New("projectName is required")
	}
	if mode != "public" && mode != "private" {
		return fmt.Errorf("invalid preview mode %q (want public or private)", mode)
	}
	patchPayload, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"sharing": map[string]any{
				"preview": map[string]any{
					"mode": mode,
				},
			},
		},
	})
	if err != nil {
		return err
	}
	_, err = dyn.Resource(ProjectsGVR).Patch(ctx, projectName, types.MergePatchType, patchPayload, metav1.PatchOptions{})
	return err
}

// ListFiles lists the files in an apps Project working copy (path -> version).
func ListFiles(ctx context.Context, cfg *rest.Config, projectName string) (map[string]string, error) {
	resp, err := verbcall.Do(ctx, cfg, ProjectsGVR, projectName, "files", verbcall.Request{
		Method: http.MethodGet,
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("apps files returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return parseFilesList(body), nil
}

func parseFilesList(raw []byte) map[string]string {
	out := map[string]string{}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return out
	}
	var entries any
	if res, ok := payload["result"].(map[string]any); ok {
		if f, exists := res["files"]; exists {
			entries = f
		}
	} else if res, ok := payload["result"].([]any); ok {
		entries = res
	} else if f, exists := payload["files"]; exists {
		entries = f
	}
	list, ok := entries.([]any)
	if !ok {
		return out
	}
	for _, item := range list {
		switch v := item.(type) {
		case string:
			if v != "" {
				out[v] = ""
			}
		case map[string]any:
			p, _ := v["path"].(string)
			if p == "" {
				p, _ = v["name"].(string)
			}
			ver, _ := v["version"].(string)
			if p != "" {
				out[p] = ver
			}
		}
	}
	return out
}

// ReadFileContent reads the UTF-8 content and opaque version of a file in an apps Project.
func ReadFileContent(ctx context.Context, cfg *rest.Config, projectName, path string) (string, string, bool, error) {
	q := url.Values{}
	q.Set("path", path)
	resp, err := verbcall.Do(ctx, cfg, ProjectsGVR, projectName, "files-content", verbcall.Request{
		Method: http.MethodGet,
		Query:  q,
	})
	if err != nil {
		return "", "", false, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", "", false, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return "", "", false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", false, fmt.Errorf("files-content returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", "", true, nil
	}
	var content, ver string
	if res, ok := payload["result"].(map[string]any); ok {
		content, _ = res["content"].(string)
		ver, _ = res["version"].(string)
	}
	if content == "" {
		content, _ = payload["content"].(string)
	}
	if ver == "" {
		ver, _ = payload["version"].(string)
	}
	return content, ver, true, nil
}

// ReadFileVersion reads the current opaque version of a single file if it exists.
func ReadFileVersion(ctx context.Context, cfg *rest.Config, projectName, path string) (string, error) {
	_, ver, _, err := ReadFileContent(ctx, cfg, projectName, path)
	return ver, err
}

// UploadFiles uploads scaffold files to an apps Project working copy, supplying
// expectedVersions for any files that already exist. When overwrite is false,
// existing files are skipped.
func UploadFiles(ctx context.Context, cfg *rest.Config, projectName string, files []scaffold.File, overwrite bool) error {
	existing, _ := ListFiles(ctx, cfg, projectName)
	expectedVersions := map[string]string{}
	type uploadFile struct {
		Name     string `json:"name"`
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	batch := make([]uploadFile, 0, len(files))
	for _, f := range files {
		if ver, ok := existing[f.Path]; ok {
			if !overwrite {
				continue
			}
			if ver == "" {
				if fetched, err := ReadFileVersion(ctx, cfg, projectName, f.Path); err == nil && fetched != "" {
					ver = fetched
				}
			}
			if ver != "" {
				expectedVersions[f.Path] = ver
			}
		}
		batch = append(batch, uploadFile{
			Name:     f.Path,
			Content:  f.Content,
			Encoding: "",
		})
	}
	if len(batch) == 0 {
		return nil
	}
	input := map[string]any{
		"dir":              "",
		"overwrite":        overwrite,
		"expectedVersions": expectedVersions,
		"files":            batch,
	}
	return callVerbEnvelope(ctx, cfg, ProjectsGVR, projectName, "files-upload", input, nil)
}

// SyncDevelopment pushes the apps Project working copy into its dev sandbox.
func SyncDevelopment(ctx context.Context, cfg *rest.Config, projectName string) error {
	return callVerbEnvelope(ctx, cfg, ProjectsGVR, projectName, "sync-development", struct{}{}, nil)
}

// AuthorizeDevelopmentPreview asks apps to authorize development preview access
// for the add-on's headless browser and returns the preview target & readiness.
func AuthorizeDevelopmentPreview(ctx context.Context, cfg *rest.Config, projectName string) (*AuthorizePreviewResponse, error) {
	var resp AuthorizePreviewResponse
	if err := callVerbEnvelope(ctx, cfg, ProjectsGVR, projectName, "authorize-development-preview", struct{}{}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// AccessURL invokes infrastructure instances/access on the preview target to obtain
// an authenticated one-time handoff URL for private previews.
func AccessURL(ctx context.Context, cfg *rest.Config, target TargetRef) (string, error) {
	gvr := gvrFromTarget(target)
	if gvr.Resource == "" || target.ResourceName == "" {
		return "", errors.New("preview target reference is incomplete")
	}
	var out struct {
		URL       string `json:"url"`
		AccessURL string `json:"accessUrl"`
	}
	if err := callVerbEnvelope(ctx, cfg, gvr, target.ResourceName, "access", struct{}{}, &out); err != nil {
		return "", err
	}
	if out.URL != "" {
		return out.URL, nil
	}
	if out.AccessURL != "" {
		return out.AccessURL, nil
	}
	return "", errors.New("instances/access returned empty URL")
}

func gvrFromTarget(target TargetRef) schema.GroupVersionResource {
	gv, err := schema.ParseGroupVersion(target.APIVersion)
	if err != nil || gv.Group == "" || gv.Version == "" {
		gv = schema.GroupVersion{Group: InfraGroup, Version: InfraVersion}
	}
	res := target.Resource
	if res == "" {
		res = "instances"
	}
	return gv.WithResource(res)
}

// ResolveBrowser resolves the Playwright browser instance according to Railframe's
// guardrail precedence:
//  1. spec.browserInstanceRef (if set)
//  2. apps-browser (if Ready)
//  3. railframe-browser (if Ready)
//  4. auto-provision railframe-browser (template="browser", values={"size":"small"})
func ResolveBrowser(ctx context.Context, dyn dynamic.Interface, preferredRef string) (string, error) {
	if preferredRef != "" {
		obj, err := dyn.Resource(InstancesGVR).Get(ctx, preferredRef, metav1.GetOptions{})
		if err != nil {
			return "", fmt.Errorf("browser instance %q: %w", preferredRef, err)
		}
		ready, phase := isInstanceReady(obj)
		if !ready {
			return "", fmt.Errorf("%w: %s (phase=%s)", ErrBrowserProvisioning, preferredRef, phase)
		}
		return preferredRef, nil
	}

	if obj, err := dyn.Resource(InstancesGVR).Get(ctx, SharedBrowserName, metav1.GetOptions{}); err == nil {
		if ready, _ := isInstanceReady(obj); ready {
			return SharedBrowserName, nil
		}
	}

	obj, err := dyn.Resource(InstancesGVR).Get(ctx, DefaultBrowserName, metav1.GetOptions{})
	if err == nil {
		ready, phase := isInstanceReady(obj)
		if !ready {
			existingName, _, _ := unstructured.NestedString(obj.Object, "spec", "values", "name")
			if strings.TrimSpace(existingName) == "" {
				// Self-heal instances provisioned without the required spec.values.name field.
				if err := unstructured.SetNestedField(obj.Object, DefaultBrowserName, "spec", "values", "name"); err == nil {
					if _, uErr := dyn.Resource(InstancesGVR).Update(ctx, obj, metav1.UpdateOptions{}); uErr != nil {
						// Recreate if in-place update is rejected.
						_ = dyn.Resource(InstancesGVR).Delete(ctx, DefaultBrowserName, metav1.DeleteOptions{})
					}
				}
			}
			return "", fmt.Errorf("%w: %s (phase=%s)", ErrBrowserProvisioning, DefaultBrowserName, phase)
		}
		return DefaultBrowserName, nil
	}
	if !apierrors.IsNotFound(err) {
		return "", err
	}

	browserCR := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": InfraGroup + "/" + InfraVersion,
			"kind":       "Instance",
			"metadata": map[string]any{
				"name": DefaultBrowserName,
			},
			"spec": map[string]any{
				"template": "browser",
				"values": map[string]any{
					"name": DefaultBrowserName,
					"size": "small",
				},
			},
		},
	}
	if _, createErr := dyn.Resource(InstancesGVR).Create(ctx, browserCR, metav1.CreateOptions{}); createErr != nil && !apierrors.IsAlreadyExists(createErr) {
		return "", fmt.Errorf("provisioning %s: %w", DefaultBrowserName, createErr)
	}
	return "", fmt.Errorf("%w: %s", ErrBrowserProvisioning, DefaultBrowserName)
}

func isInstanceReady(obj *unstructured.Unstructured) (bool, string) {
	phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
	if phase == "Ready" {
		return true, phase
	}
	conds, ok, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	if ok {
		for _, raw := range conds {
			c, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if c["type"] == "Ready" && c["status"] == "True" {
				return true, phase
			}
		}
	}
	return false, phase
}

// BrowserMCPEndpoint builds the kcp proxy URL for an infrastructure browser instance.
func BrowserMCPEndpoint(cfg *rest.Config, browserInstance string) string {
	return strings.TrimSuffix(cfg.Host, "/") +
		"/apis/infrastructure.railgrid.ai/v1alpha1/instances/" +
		url.PathEscape(browserInstance) +
		"/proxy"
}
