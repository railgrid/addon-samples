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
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"

	schedulerv1alpha1 "github.com/railgrid/addon-samples/addons/scheduler/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/scheduler/scheduler"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

const (
	worksuiteGroup = "worksuite.railgrid.ai"
	agentsGroup    = "agents.ai.railgrid.ai"
)

var (
	worksuiteDocumentsGVR = schema.GroupVersionResource{Group: worksuiteGroup, Version: "v1alpha1", Resource: "documents"}
	worksuiteLibrariesGVR = schema.GroupVersionResource{Group: worksuiteGroup, Version: "v1alpha1", Resource: "documentlibraries"}
	agentsAgentsGVR       = schema.GroupVersionResource{Group: agentsGroup, Version: "v1alpha1", Resource: "agents"}
	agentsRunsGVR         = schema.GroupVersionResource{Group: agentsGroup, Version: "v1alpha1", Resource: "runs"}
)

type worksuiteStatus struct {
	Available      bool     `json:"available"`
	DocumentCount  int      `json:"documentCount"`
	LibraryCount   int      `json:"libraryCount"`
	Libraries      []string `json:"libraries,omitempty"`
	DefaultLibrary string   `json:"defaultLibrary,omitempty"`
	Reason         string   `json:"reason,omitempty"`
}

type agentsStatus struct {
	Available  bool     `json:"available"`
	AgentCount int      `json:"agentCount"`
	RunCount   int      `json:"runCount"`
	Agents     []string `json:"agents,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

type integrationsReport struct {
	Worksuite worksuiteStatus `json:"worksuite"`
	Agents    agentsStatus    `json:"agents"`
}

// isUnavailableErr identifies errors that mean an optional platform add-on is
// not bound, not installed, or not permitted in this workspace.
func isUnavailableErr(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsNotFound(err) || apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) || apierrors.IsMethodNotSupported(err) {
		return true
	}
	if meta.IsNoMatchError(err) {
		return true
	}
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		if ve.Status == http.StatusNotFound || ve.Status == http.StatusForbidden || ve.Status == http.StatusUnauthorized || ve.Status == http.StatusMethodNotAllowed {
			return true
		}
		code := strings.ToLower(ve.Code)
		if strings.Contains(code, "notfound") || strings.Contains(code, "forbidden") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no matches for kind") ||
		strings.Contains(msg, "the server could not find the requested resource") ||
		strings.Contains(msg, "is forbidden") ||
		strings.Contains(msg, "not bound") ||
		strings.Contains(msg, "http 404") ||
		strings.Contains(msg, "http 403") ||
		strings.Contains(msg, "http 401") ||
		strings.Contains(msg, "http 405") ||
		strings.Contains(msg, "no client config")
}

func probeWorksuite(ctx context.Context, call addon.Call) worksuiteStatus {
	if call.Workspace == nil {
		return worksuiteStatus{Available: false, Reason: "workspace client unavailable"}
	}
	st := worksuiteStatus{Available: true}
	docs, err := call.Workspace.Resource(worksuiteDocumentsGVR).List(ctx, metav1.ListOptions{Limit: 100})
	if err != nil {
		if isUnavailableErr(err) {
			return worksuiteStatus{Available: false, Reason: "Worksuite is not bound or permitted in this workspace"}
		}
		klog.FromContext(ctx).V(2).Info("worksuite documents probe failed", "err", err)
		return worksuiteStatus{Available: false, Reason: "Worksuite could not be reached"}
	}
	st.DocumentCount = len(docs.Items)

	libs, err := call.Workspace.Resource(worksuiteLibrariesGVR).List(ctx, metav1.ListOptions{Limit: 50})
	if err != nil {
		if !isUnavailableErr(err) {
			klog.FromContext(ctx).V(2).Info("worksuite libraries probe failed", "err", err)
		}
		st.DefaultLibrary = "default"
		return st
	}
	st.LibraryCount = len(libs.Items)
	names := make([]string, 0, len(libs.Items))
	for _, item := range libs.Items {
		names = append(names, item.GetName())
	}
	sort.Strings(names)
	st.Libraries = names
	if len(names) > 0 {
		st.DefaultLibrary = names[0]
	} else {
		st.DefaultLibrary = "default"
	}
	return st
}

func probeAgents(ctx context.Context, call addon.Call) agentsStatus {
	if call.Workspace == nil {
		return agentsStatus{Available: false, Reason: "workspace client unavailable"}
	}
	st := agentsStatus{Available: true}
	agentList, err := call.Workspace.Resource(agentsAgentsGVR).List(ctx, metav1.ListOptions{Limit: 100})
	if err != nil {
		if isUnavailableErr(err) {
			return agentsStatus{Available: false, Reason: "Agents add-on is not bound or permitted in this workspace"}
		}
		klog.FromContext(ctx).V(2).Info("agents probe failed", "err", err)
		return agentsStatus{Available: false, Reason: "Agents add-on could not be reached"}
	}
	st.AgentCount = len(agentList.Items)
	names := make([]string, 0, len(agentList.Items))
	for _, item := range agentList.Items {
		names = append(names, item.GetName())
	}
	sort.Strings(names)
	st.Agents = names

	runs, err := call.Workspace.Resource(agentsRunsGVR).List(ctx, metav1.ListOptions{Limit: 100})
	if err == nil {
		st.RunCount = len(runs.Items)
	}
	return st
}

func handleIntegrations() func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		if err := mayReadResource(r.Context(), call, eventTypesGVR.Resource, "", "list"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		report := integrationsReport{
			Worksuite: probeWorksuite(r.Context(), call),
			Agents:    probeAgents(r.Context(), call),
		}
		addon.Result(w, report)
	}
}

type createMeetingDocInput struct {
	BookingID  string `json:"bookingId,omitempty"`
	Title      string `json:"title,omitempty"`
	Agenda     string `json:"agenda,omitempty"`
	CRMContext string `json:"crmContext,omitempty"`
	Library    string `json:"library,omitempty"`
	ParentName string `json:"parentName,omitempty"`
}

type meetingDocResult struct {
	Available       bool   `json:"available"`
	Library         string `json:"library"`
	Document        any    `json:"document,omitempty"`
	DocumentName    string `json:"documentName,omitempty"`
	Title           string `json:"title"`
	PreviewMarkdown string `json:"previewMarkdown,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

func shortDocSuffix() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().Unix()%100000)
	}
	return hex.EncodeToString(b[:])
}

func sanitizeDocName(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "meeting-notes"
	}
	return out
}

func buildMeetingNotesMarkdown(et *schedulerv1alpha1.EventType, b *scheduler.Booking, agenda, crmContext string) (string, string) {
	eventTitle := et.Spec.Title
	if eventTitle == "" {
		eventTitle = et.Name
	}
	docTitle := eventTitle
	var md strings.Builder

	if b != nil {
		docTitle = fmt.Sprintf("%s — %s (%s)", eventTitle, b.GuestName, b.StartsAt.UTC().Format("2006-01-02"))
		md.WriteString(fmt.Sprintf("# %s\n\n", docTitle))
		md.WriteString("## Meeting Summary\n\n")
		md.WriteString("| Field | Details |\n| --- | --- |\n")
		md.WriteString(fmt.Sprintf("| **Event Type** | %s (`%s`) |\n", eventTitle, et.Name))
		md.WriteString(fmt.Sprintf("| **Booking ID** | `%s` |\n", b.ID))
		md.WriteString(fmt.Sprintf("| **Guest** | %s (%s) |\n", b.GuestName, b.GuestEmail))
		md.WriteString(fmt.Sprintf("| **Host** | %s |\n", b.HostEmail))
		md.WriteString(fmt.Sprintf("| **Start (UTC)** | %s |\n", b.StartsAt.UTC().Format(time.RFC3339)))
		md.WriteString(fmt.Sprintf("| **End (UTC)** | %s |\n", b.EndsAt.UTC().Format(time.RFC3339)))
		md.WriteString(fmt.Sprintf("| **Guest Timezone** | %s |\n", b.GuestTimezone))
		md.WriteString(fmt.Sprintf("| **Duration** | %d min |\n", et.Spec.DurationMinutes))
		md.WriteString(fmt.Sprintf("| **Status** | %s |\n", b.Status))
		if et.Spec.LocationValue != "" {
			md.WriteString(fmt.Sprintf("| **Location** | %s (%s) |\n", et.Spec.LocationValue, et.Spec.LocationType))
		}
		if b.Notes != "" {
			md.WriteString(fmt.Sprintf("\n### Guest Notes\n\n%s\n", b.Notes))
		}
	} else {
		docTitle = fmt.Sprintf("%s — Meeting Notes (%s)", eventTitle, time.Now().UTC().Format("2006-01-02"))
		md.WriteString(fmt.Sprintf("# %s\n\n", docTitle))
		md.WriteString("## Meeting Summary\n\n")
		md.WriteString("| Field | Details |\n| --- | --- |\n")
		md.WriteString(fmt.Sprintf("| **Event Type** | %s (`%s`) |\n", eventTitle, et.Name))
		md.WriteString(fmt.Sprintf("| **Host** | %s |\n", et.Spec.HostEmail))
		md.WriteString(fmt.Sprintf("| **Duration** | %d min |\n", et.Spec.DurationMinutes))
		if et.Spec.LocationValue != "" {
			md.WriteString(fmt.Sprintf("| **Location** | %s (%s) |\n", et.Spec.LocationValue, et.Spec.LocationType))
		}
	}

	if trimmed := strings.TrimSpace(crmContext); trimmed != "" {
		md.WriteString("\n## CRM Context\n\n")
		md.WriteString(trimmed + "\n")
	}

	md.WriteString("\n## Agenda\n\n")
	if trimmed := strings.TrimSpace(agenda); trimmed != "" {
		md.WriteString(trimmed + "\n")
	} else {
		md.WriteString("- Introductions & goals\n- Key discussion topics\n- Decisions & open questions\n- Next steps & owners\n")
	}

	md.WriteString("\n## Discussion Notes\n\n- \n\n")
	md.WriteString("## Action Items\n\n- [ ] Follow up with summary notes\n- [ ] Confirm next milestone / follow-up booking\n")
	return docTitle, md.String()
}

func createMeetingDoc(ctx context.Context, db *database.DB, call addon.Call, eventTypeName string, in createMeetingDocInput) (meetingDocResult, error) {
	et, err := getEventTypeFromWorkspace(ctx, call, eventTypeName)
	if err != nil {
		return meetingDocResult{}, err
	}

	var booking *scheduler.Booking
	if id := strings.TrimSpace(in.BookingID); id != "" {
		b, err := scheduler.GetBooking(ctx, db.Workspace(call.Cluster), id)
		if err != nil {
			return meetingDocResult{}, err
		}
		if b.EventTypeName != et.Name {
			return meetingDocResult{}, fmt.Errorf("%w: booking %s does not belong to event type %s", scheduler.ErrInvalidInput, id, et.Name)
		}
		booking = &b
	}

	defaultTitle, markdown := buildMeetingNotesMarkdown(et, booking, in.Agenda, in.CRMContext)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = defaultTitle
	}

	lib := strings.TrimSpace(in.Library)
	if lib == "" {
		wsStatus := probeWorksuite(ctx, call)
		if !wsStatus.Available {
			return meetingDocResult{
				Available:       false,
				Library:         "default",
				Title:           title,
				PreviewMarkdown: markdown,
				Reason:          wsStatus.Reason,
			}, nil
		}
		lib = wsStatus.DefaultLibrary
		if lib == "" {
			lib = "default"
		}
	}

	if call.Config == nil {
		return meetingDocResult{
			Available:       false,
			Library:         lib,
			Title:           title,
			PreviewMarkdown: markdown,
			Reason:          "Worksuite client config unavailable in this context",
		}, nil
	}

	docName := fmt.Sprintf("notes-%s-%s", sanitizeDocName(et.Name), shortDocSuffix())
	payload := map[string]any{
		"name":     docName,
		"title":    title,
		"markdown": markdown,
	}
	if parent := strings.TrimSpace(in.ParentName); parent != "" {
		payload["parentName"] = parent
	}

	var out struct {
		Document map[string]any `json:"document"`
	}
	if err := verbcall.Call(ctx, call.Config, worksuiteLibrariesGVR, lib, "create-document", payload, &out); err != nil {
		if isUnavailableErr(err) {
			return meetingDocResult{
				Available:       false,
				Library:         lib,
				Title:           title,
				PreviewMarkdown: markdown,
				Reason:          fmt.Sprintf("Worksuite library %q is unavailable (%v)", lib, err),
			}, nil
		}
		var ve *verbcall.Error
		if errors.As(err, &ve) {
			return meetingDocResult{}, err
		}
		return meetingDocResult{}, &verbcall.Error{
			Verb:    "create-document",
			Status:  http.StatusBadGateway,
			Code:    "WorksuiteError",
			Message: err.Error(),
		}
	}

	resolvedName := docName
	if out.Document != nil {
		if n, ok := out.Document["name"].(string); ok && n != "" {
			resolvedName = n
		}
	}
	return meetingDocResult{
		Available:       true,
		Library:         lib,
		Document:        out.Document,
		DocumentName:    resolvedName,
		Title:           title,
		PreviewMarkdown: markdown,
	}, nil
}
