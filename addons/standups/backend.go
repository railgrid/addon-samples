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
	"sort"
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/klog/v2"

	standupsv1alpha1 "github.com/railgrid/addon-samples/addons/standups/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/standups/standups"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, standupTeamsGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				dateStr := strings.TrimSpace(r.URL.Query().Get("date"))
				out, err := buildOverview(r.Context(), db.Workspace(call.Cluster), call, dateStr, time.Now().UTC())
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "team-detail",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				teamName := call.Name
				if teamName == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "team name is required in the URL: /team-detail/<name>")
					return
				}
				if err := checkAllowed(r.Context(), call, standupTeamsGVR.Resource, teamName, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, checkinPromptsGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				dateStr := strings.TrimSpace(r.URL.Query().Get("date"))
				days, _ := strconv.Atoi(r.URL.Query().Get("days"))
				out, err := buildTeamDetail(r.Context(), db.Workspace(call.Cluster), call, teamName, dateStr, days, time.Now().UTC())
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "blockers",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, standupTeamsGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				limit, _ := strconv.Atoi(q.Get("limit"))
				summary, err := standups.ListBlockers(r.Context(), db.Workspace(call.Cluster), standups.BlockerFilter{
					Status: q.Get("status"),
					Team:   q.Get("team"),
					Limit:  limit,
				}, time.Now().UTC())
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, summary)
			},
		},
		{
			Name: "digest",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, standupTeamsGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				out, err := buildDigest(r.Context(), db.Workspace(call.Cluster), call, q.Get("from"), q.Get("to"), q.Get("team"), time.Now().UTC())
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				if strings.EqualFold(q.Get("format"), "markdown") {
					w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(out["markdown"].(string)))
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "export",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, standupTeamsGVR.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				q := r.URL.Query()
				fromStr, toStr, err := normalizeDateRange(q.Get("from"), q.Get("to"), 30, time.Now().UTC())
				if err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				entries, err := standups.ListEntriesByWorkspace(r.Context(), db.Workspace(call.Cluster), fromStr, toStr, strings.TrimSpace(q.Get("team")), 5000, time.Now().UTC())
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				csvBytes, err := standups.FormatCSV(entries)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="standups-%s-to-%s.csv"`, fromStr, toStr))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(csvBytes)
			},
		},
	}
}

func buildOverview(ctx context.Context, ws database.Workspace, call addon.Call, dateOverride string, now time.Time) (map[string]any, error) {
	teams, err := fetchTeams(ctx, call)
	if err != nil {
		return nil, err
	}
	prompts, err := fetchPrompts(ctx, call, "")
	if err != nil {
		return nil, err
	}
	promptsByTeam := map[string]int32{}
	for _, p := range prompts {
		promptsByTeam[p.Spec.TeamRef]++
	}

	var refDate time.Time
	if dateOverride != "" {
		refDate, err = standups.ParseDate(dateOverride)
		if err != nil {
			return nil, badInputError{msg: err.Error()}
		}
	} else {
		refDate = standups.DateOnly(now.Year(), now.Month(), now.Day())
	}
	from35 := refDate.AddDate(0, 0, -35).Format(standups.DateLayout)
	entries, err := standups.ListEntriesByWorkspace(ctx, ws, from35, refDate.AddDate(0, 0, 1).Format(standups.DateLayout), "", 5000, now)
	if err != nil {
		return nil, err
	}
	blockers, err := standups.ListBlockers(ctx, ws, standups.BlockerFilter{Status: "active", Limit: 50}, now)
	if err != nil {
		return nil, err
	}

	entriesByTeam := map[string][]standups.Entry{}
	for _, e := range entries {
		entriesByTeam[e.TeamUID] = append(entriesByTeam[e.TeamUID], e)
	}
	activeBlockersByTeam := map[string]struct{ open, escalated int32 }{}
	for _, b := range blockers.Items {
		c := activeBlockersByTeam[b.TeamUID]
		if b.BlockerStatus == standups.BlockerEscalated {
			c.escalated++
		} else if b.BlockerStatus == standups.BlockerOpen {
			c.open++
		}
		activeBlockersByTeam[b.TeamUID] = c
	}

	sort.Slice(teams, func(i, j int) bool {
		return teams[i].Spec.DisplayName < teams[j].Spec.DisplayName
	})

	summaries := make([]standups.TeamSummary, 0, len(teams))
	var activeTeams, totalMembers, entriesToday, expectedToday int32
	var weightedPartSum, weightedPartDenom int64
	var moodSum7, moodCnt7 int64
	var todayFeed []standups.Entry

	for _, t := range teams {
		teamDate := refDate
		if dateOverride == "" {
			teamDate = standups.TodayInTZ(now, t.Spec.Timezone)
		}
		teamEntries := entriesByTeam[string(t.UID)]
		tm := standups.ComputeTeamMetrics(t.Spec.Members, teamEntries, teamDate, t.Spec.ScheduleDays)
		bc := activeBlockersByTeam[string(t.UID)]
		tm.OpenBlockerCount = bc.open + bc.escalated
		tm.EscalatedCount = bc.escalated

		memberMetrics := standups.ComputeMemberMetrics(t.Spec.Members, teamEntries, teamDate, t.Spec.ScheduleDays)
		var topStreak int32
		for _, mm := range memberMetrics {
			if mm.StreakDays > topStreak {
				topStreak = mm.StreakDays
			}
		}

		if t.IsActive() {
			activeTeams++
			totalMembers += tm.MemberCount
			entriesToday += tm.EntriesToday
			expectedToday += tm.ExpectedToday
			sched7 := int64(len(standups.ScheduledDatesInWindow(teamDate, 7, t.Spec.ScheduleDays)))
			denom := int64(tm.MemberCount) * sched7
			if denom > 0 {
				weightedPartSum += tm.ParticipationBps7d * denom
				weightedPartDenom += denom
			}
		}

		teamDateStr := teamDate.Format(standups.DateLayout)
		sched7 := standups.ScheduledDatesInWindow(teamDate, 7, t.Spec.ScheduleDays)
		set7 := map[string]bool{}
		for _, d := range sched7 {
			set7[d.Format(standups.DateLayout)] = true
		}
		for _, e := range teamEntries {
			if e.EntryDate == teamDateStr {
				todayFeed = append(todayFeed, e)
			}
			if set7[e.EntryDate] && e.Mood >= 1 && e.Mood <= 5 {
				moodSum7 += int64(e.Mood)
				moodCnt7++
			}
		}

		slug := t.Spec.Slug
		if slug == "" {
			slug = t.Name
		}
		summaries = append(summaries, standups.TeamSummary{
			Name:               t.Name,
			UID:                string(t.UID),
			DisplayName:        t.Spec.DisplayName,
			Slug:               slug,
			Timezone:           t.Spec.Timezone,
			ScheduleDays:       standups.NormalizedScheduleDays(t.Spec.ScheduleDays),
			PromptHour:         t.Spec.PromptHour,
			LeadEmail:          t.Spec.LeadEmail,
			Active:             t.IsActive(),
			MemberCount:        tm.MemberCount,
			PromptCount:        promptsByTeam[t.Name],
			EntriesToday:       tm.EntriesToday,
			ExpectedToday:      tm.ExpectedToday,
			OpenBlockerCount:   tm.OpenBlockerCount,
			EscalatedCount:     tm.EscalatedCount,
			ParticipationBps7d: tm.ParticipationBps7d,
			AvgMoodScoreBps:    tm.AvgMoodScoreBps,
			TopStreakDays:      topStreak,
			TodayDate:          teamDateStr,
		})
	}

	// If no entries match exact "today", include most recent entries so the feed stays informative.
	sort.Slice(todayFeed, func(i, j int) bool {
		return todayFeed[i].SubmittedAt.After(todayFeed[j].SubmittedAt)
	})
	if len(todayFeed) == 0 && len(entries) > 0 {
		limit := len(entries)
		if limit > 8 {
			limit = 8
		}
		todayFeed = append([]standups.Entry{}, entries[:limit]...)
	}

	var overallPartBps int64
	if weightedPartDenom > 0 {
		overallPartBps = (weightedPartSum + weightedPartDenom/2) / weightedPartDenom
	}
	if todayFeed == nil {
		todayFeed = []standups.Entry{}
	}
	activeBlockers := blockers.Items
	if len(activeBlockers) > 10 {
		activeBlockers = activeBlockers[:10]
	}

	return map[string]any{
		"date": refDate.Format(standups.DateLayout),
		"kpis": map[string]any{
			"activeTeams":       activeTeams,
			"totalTeams":        int32(len(teams)),
			"totalMembers":      totalMembers,
			"entriesToday":      entriesToday,
			"expectedToday":     expectedToday,
			"participationBps7d": overallPartBps,
			"openBlockers":      blockers.OpenCount,
			"escalatedBlockers": blockers.EscalatedCount,
			"activeBlockers":    blockers.OpenCount + blockers.EscalatedCount,
			"resolvedBlockers":  blockers.ResolvedCount,
			"avgMoodScoreBps":   standups.AvgMoodScoreBps(moodSum7, moodCnt7),
		},
		"teams":          summaries,
		"todayFeed":      todayFeed,
		"activeBlockers": activeBlockers,
	}, nil
}

func buildTeamDetail(ctx context.Context, ws database.Workspace, call addon.Call, teamName, dateOverride string, days int, now time.Time) (map[string]any, error) {
	team, err := fetchTeam(ctx, call, teamName)
	if err != nil {
		return nil, err
	}
	prompts, err := fetchPrompts(ctx, call, team.Name)
	if err != nil {
		return nil, err
	}
	var selectedDate time.Time
	if dateOverride != "" {
		selectedDate, err = standups.ParseDate(dateOverride)
		if err != nil {
			return nil, badInputError{msg: err.Error()}
		}
	} else {
		selectedDate = standups.TodayInTZ(now, team.Spec.Timezone)
	}
	if days <= 0 || days > 90 {
		days = 14
	}
	today := standups.TodayInTZ(now, team.Spec.Timezone)
	fromForMetrics := today.AddDate(0, 0, -90).Format(standups.DateLayout)
	allEntries, err := standups.ListEntriesByTeam(ctx, ws, string(team.UID), fromForMetrics, "", 2000, now)
	if err != nil {
		return nil, err
	}
	selectedDateStr := selectedDate.Format(standups.DateLayout)
	recentCutoff := selectedDate.AddDate(0, 0, -(days - 1)).Format(standups.DateLayout)

	selectedEntries := []standups.Entry{}
	recentEntries := []standups.Entry{}
	availableDatesMap := map[string]bool{today.Format(standups.DateLayout): true, selectedDateStr: true}
	for _, e := range allEntries {
		availableDatesMap[e.EntryDate] = true
		if e.EntryDate == selectedDateStr {
			selectedEntries = append(selectedEntries, e)
		}
		if e.EntryDate >= recentCutoff && e.EntryDate <= selectedDateStr {
			recentEntries = append(recentEntries, e)
		}
	}
	availableDates := make([]string, 0, len(availableDatesMap))
	for d := range availableDatesMap {
		availableDates = append(availableDates, d)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(availableDates)))

	blockers, err := standups.ListBlockers(ctx, ws, standups.BlockerFilter{Status: "active", Team: team.Name, Limit: 100}, now)
	if err != nil {
		return nil, err
	}
	memberMetrics := standups.ComputeMemberMetrics(team.Spec.Members, allEntries, today, team.Spec.ScheduleDays)
	tm := standups.ComputeTeamMetrics(team.Spec.Members, allEntries, today, team.Spec.ScheduleDays)
	tm.OpenBlockerCount = blockers.OpenCount + blockers.EscalatedCount
	tm.EscalatedCount = blockers.EscalatedCount

	return map[string]any{
		"team":           team,
		"prompts":        prompts,
		"selectedDate":   selectedDateStr,
		"todayDate":      today.Format(standups.DateLayout),
		"availableDates": availableDates,
		"metrics":        tm,
		"entries":        selectedEntries,
		"recentEntries":  recentEntries,
		"members":        memberMetrics,
		"activeBlockers": blockers.Items,
	}, nil
}

func buildDigest(ctx context.Context, ws database.Workspace, call addon.Call, fromRaw, toRaw, teamFilter string, now time.Time) (map[string]any, error) {
	fromStr, toStr, err := normalizeDateRange(fromRaw, toRaw, 7, now)
	if err != nil {
		return nil, badInputError{msg: err.Error()}
	}
	teamFilter = strings.TrimSpace(teamFilter)
	teams, err := fetchTeams(ctx, call)
	if err != nil {
		return nil, err
	}
	teamMap := map[string]standupsv1alpha1.StandupTeam{}
	for _, t := range teams {
		teamMap[t.Name] = t
	}
	entries, err := standups.ListEntriesByWorkspace(ctx, ws, fromStr, toStr, teamFilter, 5000, now)
	if err != nil {
		return nil, err
	}
	blockers, err := standups.ListBlockers(ctx, ws, standups.BlockerFilter{Status: "active", Team: teamFilter, Limit: 200}, now)
	if err != nil {
		return nil, err
	}

	byTeam := map[string][]standups.Entry{}
	blockersByTeam := map[string][]standups.Entry{}
	teamOrder := map[string]bool{}
	for _, e := range entries {
		byTeam[e.TeamName] = append(byTeam[e.TeamName], e)
		teamOrder[e.TeamName] = true
	}
	for _, b := range blockers.Items {
		blockersByTeam[b.TeamName] = append(blockersByTeam[b.TeamName], b)
		teamOrder[b.TeamName] = true
	}
	names := make([]string, 0, len(teamOrder))
	for n := range teamOrder {
		names = append(names, n)
	}
	sort.Strings(names)

	fromDate, _ := standups.ParseDate(fromStr)
	toDate, _ := standups.ParseDate(toStr)
	windowDays := int(toDate.Sub(fromDate)/(24*time.Hour)) + 1
	if windowDays < 1 {
		windowDays = 1
	}

	sections := make([]standups.DigestTeamSection, 0, len(names))
	var totalEntries, totalBlockers int32
	var moodSum, moodCnt int64
	for _, name := range names {
		tEntries := byTeam[name]
		tBlockers := blockersByTeam[name]
		display := name
		var partBps int64
		if t, ok := teamMap[name]; ok {
			display = t.Spec.DisplayName
			sched := standups.ScheduledDatesInWindow(toDate, windowDays, t.Spec.ScheduleDays)
			unique := map[string]bool{}
			for _, e := range tEntries {
				unique[strings.ToLower(e.AuthorEmail)+"|"+e.EntryDate] = true
			}
			partBps = standups.ParticipationBps(int64(len(unique)), int64(len(t.Spec.Members))*int64(len(sched)))
		}
		var tMoodSum, tMoodCnt int64
		for _, e := range tEntries {
			if e.Mood >= 1 && e.Mood <= 5 {
				tMoodSum += int64(e.Mood)
				tMoodCnt++
				moodSum += int64(e.Mood)
				moodCnt++
			}
		}
		totalEntries += int32(len(tEntries))
		totalBlockers += int32(len(tBlockers))
		sections = append(sections, standups.DigestTeamSection{
			TeamName:         name,
			DisplayName:      display,
			EntryCount:       int32(len(tEntries)),
			OpenBlockerCount: int32(len(tBlockers)),
			AvgMoodScoreBps:  standups.AvgMoodScoreBps(tMoodSum, tMoodCnt),
			ParticipationBps: partBps,
			Entries:          tEntries,
			ActiveBlockers:   tBlockers,
		})
	}

	markdown := standups.FormatMarkdownDigest(fromStr, toStr, sections)
	return map[string]any{
		"from":             fromStr,
		"to":               toStr,
		"team":             teamFilter,
		"entryCount":       totalEntries,
		"openBlockerCount": totalBlockers,
		"avgMoodScoreBps":  standups.AvgMoodScoreBps(moodSum, moodCnt),
		"markdown":         markdown,
		"teams":            sections,
	}, nil
}

func normalizeDateRange(fromRaw, toRaw string, defaultDays int, now time.Time) (string, string, error) {
	var toDate time.Time
	var err error
	if strings.TrimSpace(toRaw) == "" {
		toDate = standups.DateOnly(now.Year(), now.Month(), now.Day())
	} else {
		toDate, err = standups.ParseDate(toRaw)
		if err != nil {
			return "", "", err
		}
	}
	var fromDate time.Time
	if strings.TrimSpace(fromRaw) == "" {
		fromDate = toDate.AddDate(0, 0, -(defaultDays - 1))
	} else {
		fromDate, err = standups.ParseDate(fromRaw)
		if err != nil {
			return "", "", err
		}
	}
	if fromDate.After(toDate) {
		return "", "", errors.New("from date must be on or before to date")
	}
	if toDate.Sub(fromDate) > 366*24*time.Hour {
		return "", "", errors.New("date range cannot exceed 366 days")
	}
	return fromDate.Format(standups.DateLayout), toDate.Format(standups.DateLayout), nil
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func checkAllowed(ctx context.Context, call addon.Call, resource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    standupsv1alpha1.GroupName,
		Version:  standupsv1alpha1.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s %s: %w", verb, resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, resource)
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
