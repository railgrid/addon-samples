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
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	standupsv1alpha1 "github.com/railgrid/addon-samples/addons/standups/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/standups/standups"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

type submitCheckinInput struct {
	PromptName  string            `json:"promptName"`
	EntryDate   string            `json:"entryDate"`
	AuthorName  string            `json:"authorName"`
	AuthorEmail string            `json:"authorEmail"`
	Yesterday   string            `json:"yesterday"`
	Today       string            `json:"today"`
	Answers     map[string]string `json:"answers"`
	BlockerText string            `json:"blockerText"`
	Mood        int32             `json:"mood"`
}

type escalateBlockerInput struct {
	EntryID string `json:"entryId"`
	Owner   string `json:"owner"`
}

type resolveBlockerInput struct {
	EntryID    string `json:"entryId"`
	Resolution string `json:"resolution"`
}

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: standupTeamsGVR.Resource,
			Name:     "submit-checkin",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := checkAllowed(r.Context(), call, standupTeamsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in submitCheckinInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				entry, err := performSubmitCheckin(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"entry": entry})
			},
		},
		{
			Resource: standupTeamsGVR.Resource,
			Name:     "escalate-blocker",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := checkAllowed(r.Context(), call, standupTeamsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in escalateBlockerInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				entry, err := performEscalateBlocker(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"entry": entry})
			},
		},
		{
			Resource: standupTeamsGVR.Resource,
			Name:     "resolve-blocker",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := checkAllowed(r.Context(), call, standupTeamsGVR.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in resolveBlockerInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				entry, err := performResolveBlocker(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"entry": entry})
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("this verb only accepts POST, not %s", r.Method))
	return false
}

type badInputError struct{ msg string }

func (e badInputError) Error() string { return e.msg }

type notFoundError struct{ msg string }

func (e notFoundError) Error() string { return e.msg }

func handleDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var bi badInputError
	var nf notFoundError
	switch {
	case errors.As(err, &bi):
		addon.Fail(w, http.StatusBadRequest, "BadInput", bi.msg)
	case errors.As(err, &nf), errors.Is(err, standups.ErrNotFound):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case errors.Is(err, standups.ErrNoBlocker), errors.Is(err, standups.ErrInvalidState):
		addon.Fail(w, http.StatusConflict, "InvalidState", err.Error())
	default:
		databaseFailed(w, r, err)
	}
}

func performSubmitCheckin(ctx context.Context, ws database.Workspace, call addon.Call, teamName string, in submitCheckinInput) (standups.Entry, error) {
	team, err := fetchTeam(ctx, call, teamName)
	if err != nil {
		return standups.Entry{}, err
	}
	prompts, err := fetchPrompts(ctx, call, team.Name)
	if err != nil {
		return standups.Entry{}, err
	}

	var prompt *standupsv1alpha1.CheckinPrompt
	promptName := strings.TrimSpace(in.PromptName)
	if promptName != "" {
		for i := range prompts {
			if prompts[i].Name == promptName {
				prompt = &prompts[i]
				break
			}
		}
		if prompt == nil {
			return standups.Entry{}, badInputError{msg: fmt.Sprintf("prompt %q does not exist or does not belong to team %q", promptName, team.Name)}
		}
	} else {
		var active []standupsv1alpha1.CheckinPrompt
		for _, p := range prompts {
			if p.IsActive() {
				active = append(active, p)
			}
		}
		if len(active) == 1 {
			prompt = &active[0]
		} else if len(prompts) == 1 {
			prompt = &prompts[0]
		} else {
			return standups.Entry{}, badInputError{msg: "promptName is required when the team has zero or multiple prompts"}
		}
	}

	if in.Mood < 1 || in.Mood > 5 {
		return standups.Entry{}, badInputError{msg: "mood must be an integer between 1 and 5"}
	}
	authorEmail := strings.ToLower(strings.TrimSpace(in.AuthorEmail))
	if authorEmail == "" && call.Caller != nil && strings.Contains(call.Caller.GetName(), "@") {
		authorEmail = strings.ToLower(call.Caller.GetName())
	}
	if authorEmail == "" {
		return standups.Entry{}, badInputError{msg: "authorEmail is required"}
	}
	authorName := strings.TrimSpace(in.AuthorName)
	if authorName == "" {
		for _, m := range team.Spec.Members {
			if strings.EqualFold(m.Email, authorEmail) {
				authorName = m.Name
				break
			}
		}
		if authorName == "" {
			authorName = authorEmail
		}
	}

	now := time.Now().UTC()
	entryDate := strings.TrimSpace(in.EntryDate)
	if entryDate == "" {
		entryDate = standups.TodayInTZ(now, team.Spec.Timezone).Format(standups.DateLayout)
	} else {
		parsed, err := standups.ParseDate(entryDate)
		if err != nil {
			return standups.Entry{}, badInputError{msg: err.Error()}
		}
		entryDate = parsed.Format(standups.DateLayout)
	}

	saved, err := standups.UpsertEntry(ctx, ws, standups.SubmitInput{
		TeamUID:     string(team.UID),
		TeamName:    team.Name,
		PromptUID:   string(prompt.UID),
		PromptName:  prompt.Name,
		EntryDate:   entryDate,
		AuthorName:  authorName,
		AuthorEmail: authorEmail,
		Yesterday:   in.Yesterday,
		Today:       in.Today,
		Answers:     in.Answers,
		BlockerText: in.BlockerText,
		Mood:        in.Mood,
		Now:         now,
	})
	if err != nil {
		return standups.Entry{}, err
	}

	// Best-effort status sync so list views reflect the new check-in immediately.
	refreshTeamAndPromptStatusBestEffort(ctx, ws, call, team, prompt, now)
	return saved, nil
}

func performEscalateBlocker(ctx context.Context, ws database.Workspace, call addon.Call, teamName string, in escalateBlockerInput) (standups.Entry, error) {
	if strings.TrimSpace(in.EntryID) == "" {
		return standups.Entry{}, badInputError{msg: "entryId is required"}
	}
	team, err := fetchTeam(ctx, call, teamName)
	if err != nil {
		return standups.Entry{}, err
	}
	now := time.Now().UTC()
	owner := strings.TrimSpace(in.Owner)
	if owner == "" && team.Spec.LeadEmail != "" {
		owner = team.Spec.LeadEmail
	}
	saved, err := standups.EscalateBlocker(ctx, ws, string(team.UID), in.EntryID, owner, now)
	if err != nil {
		return standups.Entry{}, err
	}
	refreshTeamAndPromptStatusBestEffort(ctx, ws, call, team, nil, now)
	return saved, nil
}

func performResolveBlocker(ctx context.Context, ws database.Workspace, call addon.Call, teamName string, in resolveBlockerInput) (standups.Entry, error) {
	if strings.TrimSpace(in.EntryID) == "" {
		return standups.Entry{}, badInputError{msg: "entryId is required"}
	}
	team, err := fetchTeam(ctx, call, teamName)
	if err != nil {
		return standups.Entry{}, err
	}
	now := time.Now().UTC()
	saved, err := standups.ResolveBlocker(ctx, ws, string(team.UID), in.EntryID, in.Resolution, now)
	if err != nil {
		return standups.Entry{}, err
	}
	refreshTeamAndPromptStatusBestEffort(ctx, ws, call, team, nil, now)
	return saved, nil
}

func fetchTeam(ctx context.Context, call addon.Call, name string) (*standupsv1alpha1.StandupTeam, error) {
	obj, err := call.Workspace.Resource(standupTeamsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, notFoundError{msg: fmt.Sprintf("standup team %q not found", name)}
		}
		return nil, err
	}
	var team standupsv1alpha1.StandupTeam
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &team); err != nil {
		return nil, err
	}
	return &team, nil
}

func fetchTeams(ctx context.Context, call addon.Call) ([]standupsv1alpha1.StandupTeam, error) {
	list, err := call.Workspace.Resource(standupTeamsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]standupsv1alpha1.StandupTeam, 0, len(list.Items))
	for _, item := range list.Items {
		var team standupsv1alpha1.StandupTeam
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &team); err != nil {
			return nil, err
		}
		if team.DeletionTimestamp.IsZero() {
			out = append(out, team)
		}
	}
	return out, nil
}

func fetchPrompts(ctx context.Context, call addon.Call, teamName string) ([]standupsv1alpha1.CheckinPrompt, error) {
	list, err := call.Workspace.Resource(checkinPromptsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]standupsv1alpha1.CheckinPrompt, 0, len(list.Items))
	for _, item := range list.Items {
		var prompt standupsv1alpha1.CheckinPrompt
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &prompt); err != nil {
			return nil, err
		}
		if !prompt.DeletionTimestamp.IsZero() {
			continue
		}
		if teamName != "" && prompt.Spec.TeamRef != teamName {
			continue
		}
		out = append(out, prompt)
	}
	return out, nil
}

func refreshTeamAndPromptStatusBestEffort(ctx context.Context, ws database.Workspace, call addon.Call, team *standupsv1alpha1.StandupTeam, prompt *standupsv1alpha1.CheckinPrompt, now time.Time) {
	if team == nil {
		return
	}
	today := standups.TodayInTZ(now, team.Spec.Timezone)
	fromDate := today.AddDate(0, 0, -35).Format(standups.DateLayout)
	entries, err := standups.ListEntriesByTeam(ctx, ws, string(team.UID), fromDate, "", 2000, now)
	if err != nil {
		return
	}
	blockers, err := standups.ListBlockers(ctx, ws, standups.BlockerFilter{Status: "active", Team: team.Name, Limit: 500}, now)
	if err != nil {
		return
	}
	prompts, err := fetchPrompts(ctx, call, team.Name)
	if err != nil {
		return
	}
	tm := standups.ComputeTeamMetrics(team.Spec.Members, entries, today, team.Spec.ScheduleDays)
	tm.OpenBlockerCount = blockers.OpenCount + blockers.EscalatedCount

	team.Status.MemberCount = tm.MemberCount
	team.Status.PromptCount = int32(len(prompts))
	team.Status.OpenBlockerCount = tm.OpenBlockerCount
	team.Status.EntriesToday = tm.EntriesToday
	team.Status.ParticipationBps7d = tm.ParticipationBps7d
	team.Status.AvgMoodScoreBps = tm.AvgMoodScoreBps
	team.Status.ObservedGeneration = team.Generation
	if raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(team); err == nil {
		_, _ = call.Workspace.Resource(standupTeamsGVR).UpdateStatus(ctx, &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{})
	}

	if prompt != nil {
		pEntries, err := standups.ListEntriesByPrompt(ctx, ws, string(prompt.UID), 5000, now)
		if err != nil {
			return
		}
		pm := standups.ComputePromptMetrics(int32(len(team.Spec.Members)), pEntries, today, team.Spec.ScheduleDays)
		prompt.Status.EntryCount = pm.EntryCount
		prompt.Status.LastEntryDate = pm.LastEntryDate
		prompt.Status.ParticipationBps30d = pm.ParticipationBps30d
		prompt.Status.ObservedGeneration = prompt.Generation
		if raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(prompt); err == nil {
			_, _ = call.Workspace.Resource(checkinPromptsGVR).UpdateStatus(ctx, &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{})
		}
	}
}
