/*
Copyright 2026 The Railgrid Contributors.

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
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	"github.com/railgrid/addon-samples/addons/recruiting/recruiting"
)

// Platform integration GVRs declared as optional Uses in main.go.
var (
	worksuiteDocumentsGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibrariesGVR = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}

	codeRepositoriesGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePullRequestsGVR = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}

	agentsAgentsGVR = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
)

const maxIntegrationItems = 50

// isIntegrationUnavailable returns true when an optional platform API is absent,
// unbound, forbidden, or unsupported so handlers degrade cleanly with
// available: false instead of HTTP 500.
func isIntegrationUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsNotFound(err) ||
		apierrors.IsForbidden(err) ||
		apierrors.IsMethodNotSupported(err) ||
		apierrors.IsUnauthorized(err) ||
		meta.IsNoMatchError(err) {
		return true
	}
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		if ve.Status == http.StatusNotFound ||
			ve.Status == http.StatusForbidden ||
			ve.Status == http.StatusMethodNotAllowed ||
			ve.Status == http.StatusUnauthorized ||
			ve.Code == "NotFound" ||
			ve.Code == "Forbidden" {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "the server could not find the requested resource") ||
		strings.Contains(msg, "no matches for kind") ||
		strings.Contains(msg, "forbidden") ||
		strings.Contains(msg, "not found") ||
		strings.Contains(msg, "unauthorized") ||
		strings.Contains(msg, "method not allowed") ||
		strings.Contains(msg, "http 401") ||
		strings.Contains(msg, "http 403") ||
		strings.Contains(msg, "http 404") ||
		strings.Contains(msg, "http 405")
}

func nestedString(obj map[string]any, fields ...string) string {
	val, found, err := unstructured.NestedString(obj, fields...)
	if err != nil || !found {
		return ""
	}
	return val
}

func nestedStringSlice(obj map[string]any, fields ...string) []string {
	val, found, err := unstructured.NestedStringSlice(obj, fields...)
	if err != nil || !found {
		return nil
	}
	return val
}

func summarizeConditionReady(obj map[string]any) string {
	conds, found, err := unstructured.NestedSlice(obj, "status", "conditions")
	if err != nil || !found {
		return ""
	}
	for _, raw := range conds {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if t, _ := m["type"].(string); t == "Ready" {
			s, _ := m["status"].(string)
			r, _ := m["reason"].(string)
			if s == "True" {
				return "Ready"
			}
			if r != "" {
				return r
			}
			return s
		}
	}
	return ""
}

func listOptional(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource) (*unstructured.UnstructuredList, bool, error) {
	if call.Workspace == nil {
		return nil, false, nil
	}
	list, err := call.Workspace.Resource(gvr).List(ctx, metav1.ListOptions{})
	if err != nil {
		if isIntegrationUnavailable(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return list, true, nil
}

func buildIntegrations(ctx context.Context, call addon.Call) map[string]any {
	return map[string]any{
		"worksuite": probeWorksuite(ctx, call),
		"code":      probeCode(ctx, call),
		"agents":    probeAgents(ctx, call),
	}
}

func probeWorksuite(ctx context.Context, call addon.Call) map[string]any {
	docList, docOK, docErr := listOptional(ctx, call, worksuiteDocumentsGVR)
	libList, libOK, _ := listOptional(ctx, call, worksuiteLibrariesGVR)
	if !docOK && !libOK {
		reason := "Worksuite add-on is not bound in this workspace."
		if docErr != nil {
			reason = docErr.Error()
		}
		return map[string]any{
			"available":     false,
			"reason":        reason,
			"documentCount": 0,
			"libraryCount":  0,
			"libraries":     []map[string]any{},
			"documents":     []map[string]any{},
		}
	}
	libraries := make([]map[string]any, 0)
	libCount := 0
	if libList != nil {
		libCount = len(libList.Items)
		for i, item := range libList.Items {
			if i >= maxIntegrationItems {
				break
			}
			libraries = append(libraries, map[string]any{
				"name":        item.GetName(),
				"displayName": firstNonEmpty(nestedString(item.Object, "spec", "displayName"), item.GetName()),
			})
		}
	}
	// Worksuite serves documentlibraries/default virtually when 0 DocumentLibrary CRs exist.
	if len(libraries) == 0 {
		libraries = append(libraries, map[string]any{
			"name":        "default",
			"displayName": "Default Library",
		})
	}
	docs := make([]map[string]any, 0)
	docCount := 0
	if docList != nil {
		docCount = len(docList.Items)
		for i, item := range docList.Items {
			if i >= maxIntegrationItems {
				break
			}
			docs = append(docs, map[string]any{
				"name":  item.GetName(),
				"title": firstNonEmpty(nestedString(item.Object, "spec", "title"), item.GetName()),
			})
		}
	}
	return map[string]any{
		"available":     true,
		"documentCount": docCount,
		"libraryCount":  libCount,
		"libraries":     libraries,
		"documents":     docs,
	}
}

func probeCode(ctx context.Context, call addon.Call) map[string]any {
	repoList, repoOK, repoErr := listOptional(ctx, call, codeRepositoriesGVR)
	prList, prOK, prErr := listOptional(ctx, call, codePullRequestsGVR)
	if !repoOK && !prOK {
		reason := "Code add-on is not bound in this workspace."
		if repoErr != nil {
			reason = repoErr.Error()
		} else if prErr != nil {
			reason = prErr.Error()
		}
		return map[string]any{
			"available":        false,
			"reason":           reason,
			"repositoryCount":  0,
			"pullRequestCount": 0,
			"repositories":     []map[string]any{},
			"pullRequests":     []map[string]any{},
		}
	}
	repos := make([]map[string]any, 0)
	repoCount := 0
	if repoList != nil {
		repoCount = len(repoList.Items)
		for i, item := range repoList.Items {
			if i >= maxIntegrationItems {
				break
			}
			repos = append(repos, map[string]any{
				"name":          item.GetName(),
				"displayName":   firstNonEmpty(nestedString(item.Object, "spec", "displayName"), nestedString(item.Object, "spec", "repo"), item.GetName()),
				"defaultBranch": firstNonEmpty(nestedString(item.Object, "spec", "defaultBranch"), nestedString(item.Object, "status", "defaultBranch"), "main"),
				"url":           firstNonEmpty(nestedString(item.Object, "spec", "url"), nestedString(item.Object, "status", "webURL")),
				"status":        summarizeConditionReady(item.Object),
			})
		}
	}
	prs := make([]map[string]any, 0)
	prCount := 0
	if prList != nil {
		prCount = len(prList.Items)
		for i, item := range prList.Items {
			if i >= maxIntegrationItems {
				break
			}
			prs = append(prs, map[string]any{
				"name":       item.GetName(),
				"title":      firstNonEmpty(nestedString(item.Object, "spec", "title"), item.GetName()),
				"repository": firstNonEmpty(nestedString(item.Object, "spec", "repositoryRef"), nestedString(item.Object, "spec", "repository")),
				"state":      firstNonEmpty(nestedString(item.Object, "spec", "state"), nestedString(item.Object, "status", "phase"), nestedString(item.Object, "status", "state"), "open"),
				"author":     firstNonEmpty(nestedString(item.Object, "spec", "author"), nestedString(item.Object, "status", "author")),
				"url":        firstNonEmpty(nestedString(item.Object, "spec", "url"), nestedString(item.Object, "status", "htmlURL"), nestedString(item.Object, "status", "url")),
			})
		}
	}
	return map[string]any{
		"available":        true,
		"repositoryCount":  repoCount,
		"pullRequestCount": prCount,
		"repositories":     repos,
		"pullRequests":     prs,
	}
}

func probeAgents(ctx context.Context, call addon.Call) map[string]any {
	agentList, ok, err := listOptional(ctx, call, agentsAgentsGVR)
	if !ok {
		reason := "Agents add-on is not bound in this workspace."
		if err != nil {
			reason = err.Error()
		}
		return map[string]any{
			"available":  false,
			"reason":     reason,
			"agentCount": 0,
			"agents":     []map[string]any{},
		}
	}
	items := make([]map[string]any, 0)
	count := 0
	if agentList != nil {
		count = len(agentList.Items)
		for i, item := range agentList.Items {
			if i >= maxIntegrationItems {
				break
			}
			items = append(items, map[string]any{
				"name":        item.GetName(),
				"displayName": firstNonEmpty(nestedString(item.Object, "spec", "displayName"), item.GetName()),
				"description": nestedString(item.Object, "spec", "description"),
				"tags":        nestedStringSlice(item.Object, "spec", "skillTags"),
			})
		}
	}
	return map[string]any{
		"available":  true,
		"agentCount": count,
		"agents":     items,
	}
}

// discoverWorksuiteLibrary returns the requested library name, discovers the
// first existing DocumentLibrary CR, or falls back to Worksuite's virtual
// "default" library without pre-checking GET documentlibraries/default.
func discoverWorksuiteLibrary(ctx context.Context, call addon.Call, requested string) string {
	if lib := strings.TrimSpace(requested); lib != "" {
		return lib
	}
	if libList, ok, _ := listOptional(ctx, call, worksuiteLibrariesGVR); ok && libList != nil && len(libList.Items) > 0 {
		return libList.Items[0].GetName()
	}
	return "default"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func randomSuffix() string {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().Unix()%100000)
	}
	return hex.EncodeToString(b[:])
}

func slugDNSLabel(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 48 {
		out = strings.TrimRight(out[:48], "-")
	}
	return out
}

func mdEscapeCell(s string) string {
	out := strings.ReplaceAll(strings.TrimSpace(s), "|", `\|`)
	return strings.ReplaceAll(out, "\n", " ")
}

func buildInterviewPacketMarkdown(
	cand recruiting.CandidateView,
	job *recruiting.JobView,
	scorecards []recruiting.Scorecard,
	criteriaAverages []recruiting.CriterionAverage,
	consensus recruiting.ConsensusSummary,
	customNotes string,
) string {
	var b strings.Builder
	roleTitle := cand.JobRef
	if job != nil && job.Title != "" {
		roleTitle = job.Title
		if job.Code != "" {
			roleTitle = fmt.Sprintf("%s (%s)", job.Title, job.Code)
		}
	}

	stageText := cand.Stage
	if stageText == "" {
		stageText = recruiting.StageApplied
	}
	stageDisplay := strings.ToUpper(stageText[:1]) + stageText[1:]

	fmt.Fprintf(&b, "# Interview Packet & Offer Brief: %s\n\n", cand.FullName)
	fmt.Fprintf(&b, "> **Role:** %s · **Stage:** %s · **Consensus:** **%s** (%s / 4.00 across %d scorecards)\n\n",
		roleTitle,
		stageDisplay,
		consensus.Label,
		recruiting.FormatScore(consensus.AvgScoreHundredths),
		consensus.ScorecardCount,
	)

	b.WriteString("## Candidate Snapshot\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Candidate | %s (`%s`) |\n", mdEscapeCell(cand.FullName), cand.Name)
	fmt.Fprintf(&b, "| Email | %s |\n", mdEscapeCell(cand.Email))
	fmt.Fprintf(&b, "| Requisition | %s |\n", mdEscapeCell(roleTitle))
	if cand.CurrentCompany != "" {
		fmt.Fprintf(&b, "| Current Company | %s |\n", mdEscapeCell(cand.CurrentCompany))
	}
	if cand.Location != "" {
		fmt.Fprintf(&b, "| Location | %s |\n", mdEscapeCell(cand.Location))
	}
	fmt.Fprintf(&b, "| Source | %s", mdEscapeCell(cand.Source))
	if cand.Referrer != "" {
		fmt.Fprintf(&b, " (via %s)", mdEscapeCell(cand.Referrer))
	}
	b.WriteString(" |\n")
	fmt.Fprintf(&b, "| Applied | %s |\n", firstNonEmpty(cand.AppliedAt, "—"))
	fmt.Fprintf(&b, "| Stage Entered | %s (%d days in stage · %d days total) |\n", firstNonEmpty(cand.StageEnteredAt, "—"), cand.DaysInStage, cand.DaysInPipeline)
	if job != nil && (job.HiringManager != "" || job.Recruiter != "") {
		fmt.Fprintf(&b, "| Hiring Team | HM: %s · Recruiter: %s |\n", firstNonEmpty(job.HiringManager, "—"), firstNonEmpty(job.Recruiter, "—"))
	}
	if cand.RepositoryRef != "" {
		fmt.Fprintf(&b, "| Take-Home Repository | `%s` |\n", cand.RepositoryRef)
	}
	if cand.PullRequestRef != "" {
		fmt.Fprintf(&b, "| Take-Home PR | `%s` |\n", cand.PullRequestRef)
	}
	if cand.ScheduledBookingRef != "" {
		fmt.Fprintf(&b, "| Scheduled Interview Ref | `%s` |\n", cand.ScheduledBookingRef)
	}
	if cand.OnboardingJourneyRef != "" {
		fmt.Fprintf(&b, "| Onboarding Journey Ref | `%s` |\n", cand.OnboardingJourneyRef)
	}
	b.WriteString("\n")

	if strings.TrimSpace(customNotes) != "" {
		b.WriteString("## Hiring Committee / Offer Brief Notes\n\n")
		b.WriteString(strings.TrimSpace(customNotes))
		b.WriteString("\n\n")
	}

	b.WriteString("## Hiring Consensus Summary\n\n")
	b.WriteString("| Verdict | Avg Score | Strong Yes | Yes | No | Strong No |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	fmt.Fprintf(&b, "| **%s** | %s / 4.00 | %d | %d | %d | %d |\n\n",
		consensus.Label,
		recruiting.FormatScore(consensus.AvgScoreHundredths),
		consensus.StrongYesCount,
		consensus.YesCount,
		consensus.NoCount,
		consensus.StrongNoCount,
	)

	if len(criteriaAverages) > 0 {
		b.WriteString("## Rubric Criterion Averages\n\n")
		b.WriteString("| Criterion | Reviews | Average (1–4) |\n| --- | --- | --- |\n")
		for _, avg := range criteriaAverages {
			score := "—"
			if avg.Count > 0 {
				score = fmt.Sprintf("%s / 4.00", recruiting.FormatScore(avg.AvgScoreHundredths))
			}
			fmt.Fprintf(&b, "| %s | %d | %s |\n", mdEscapeCell(avg.Criterion), avg.Count, score)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Structured Interview Scorecards\n\n")
	if len(scorecards) == 0 {
		b.WriteString("_No scorecards submitted yet._\n\n")
	} else {
		for _, sc := range scorecards {
			fmt.Fprintf(&b, "### %s — %s (%s · %d/4)\n\n", sc.InterviewerName, strings.ReplaceAll(sc.Recommendation, "_", " "), sc.Stage, sc.OverallScore)
			fmt.Fprintf(&b, "- **Reviewer:** %s (`%s`) · **Submitted:** %s\n", sc.InterviewerName, sc.InterviewerEmail, sc.SubmittedAt.UTC().Format("2006-01-02"))
			if sc.Summary != "" {
				fmt.Fprintf(&b, "- **Summary:** %s\n", sc.Summary)
			}
			if sc.Strengths != "" {
				fmt.Fprintf(&b, "- **Strengths:** %s\n", sc.Strengths)
			}
			if sc.Concerns != "" {
				fmt.Fprintf(&b, "- **Concerns:** %s\n", sc.Concerns)
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("## Next Steps Checklist\n\n")
	b.WriteString("- [ ] Confirm hiring committee alignment & level calibration\n")
	b.WriteString("- [ ] Verify compensation band and target start date\n")
	b.WriteString("- [ ] Deliver offer & initiate employee onboarding handoff\n\n")
	b.WriteString("---\n_Generated by Railgrid Recruiting._\n")
	return b.String()
}
