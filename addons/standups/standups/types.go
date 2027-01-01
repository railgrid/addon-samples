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

// Package standups implements the async team check-ins and blocker radar
// domain logic, exact integer metrics, Markdown/CSV formatting, and every
// Postgres statement scoped through sdk/database.Workspace.
package standups

import "time"

// Blocker lifecycle states stored in standup_entries.blocker_status.
const (
	BlockerNone      = "none"
	BlockerOpen      = "open"
	BlockerEscalated = "escalated"
	BlockerResolved  = "resolved"
)

// Entry is one member's async check-in submission for a given team, prompt, and date.
type Entry struct {
	ID                 string            `json:"id"`
	TeamUID            string            `json:"teamUid"`
	TeamName           string            `json:"teamName"`
	PromptUID          string            `json:"promptUid"`
	PromptName         string            `json:"promptName"`
	EntryDate          string            `json:"entryDate"`
	AuthorName         string            `json:"authorName"`
	AuthorEmail        string            `json:"authorEmail"`
	Yesterday          string            `json:"yesterday"`
	Today              string            `json:"today"`
	Answers            map[string]string `json:"answers"`
	BlockerText        string            `json:"blockerText"`
	HasBlocker         bool              `json:"hasBlocker"`
	BlockerStatus      string            `json:"blockerStatus"`
	BlockerOwner       string            `json:"blockerOwner"`
	BlockerEscalatedAt *time.Time        `json:"blockerEscalatedAt,omitempty"`
	BlockerResolvedAt  *time.Time        `json:"blockerResolvedAt,omitempty"`
	BlockerResolution  string            `json:"blockerResolution"`
	Mood               int32             `json:"mood"`
	SubmittedAt        time.Time         `json:"submittedAt"`
	UpdatedAt          time.Time         `json:"updatedAt"`
	AgeHours           int64             `json:"ageHours,omitempty"`
	ResolutionHours    int64             `json:"resolutionHours,omitempty"`
}

// SubmitInput carries validated parameters for an idempotent daily check-in upsert.
type SubmitInput struct {
	TeamUID     string
	TeamName    string
	PromptUID   string
	PromptName  string
	EntryDate   string // YYYY-MM-DD in team timezone
	AuthorName  string
	AuthorEmail string
	Yesterday   string
	Today       string
	Answers     map[string]string
	BlockerText string
	Mood        int32
	Now         time.Time
}

// BlockerFilter narrows ListBlockers queries.
type BlockerFilter struct {
	Status string // "", "active" (open|escalated), "open", "escalated", "resolved", "all"
	Team   string // optional team metadata.name
	Limit  int
}

// BlockerSummary carries blocker counts across the workspace.
type BlockerSummary struct {
	OpenCount      int32   `json:"openCount"`
	EscalatedCount int32   `json:"escalatedCount"`
	ResolvedCount  int32   `json:"resolvedCount"`
	Items          []Entry `json:"items"`
}

// MemberMetrics holds exact integer participation, streak, and mood metrics for a team member.
type MemberMetrics struct {
	Name                string `json:"name"`
	Email               string `json:"email"`
	Role                string `json:"role"`
	SubmittedToday      bool   `json:"submittedToday"`
	StreakDays          int32  `json:"streakDays"`
	Entries7d           int32  `json:"entries7d"`
	ExpectedDays7d      int32  `json:"expectedDays7d"`
	ParticipationBps7d  int64  `json:"participationBps7d"`
	Entries30d          int32  `json:"entries30d"`
	ExpectedDays30d     int32  `json:"expectedDays30d"`
	ParticipationBps30d int64  `json:"participationBps30d"`
	AvgMoodScoreBps     int64  `json:"avgMoodScoreBps"`
	OpenBlockers        int32  `json:"openBlockers"`
	LastEntryDate       string `json:"lastEntryDate"`
}

// TeamMetrics summarizes a team's status and rollups computed from standup_entries.
type TeamMetrics struct {
	MemberCount        int32 `json:"memberCount"`
	EntriesToday       int32 `json:"entriesToday"`
	ExpectedToday      int32 `json:"expectedToday"`
	OpenBlockerCount   int32 `json:"openBlockerCount"`
	EscalatedCount     int32 `json:"escalatedCount"`
	ParticipationBps7d int64 `json:"participationBps7d"`
	AvgMoodScoreBps    int64 `json:"avgMoodScoreBps"`
}

// PromptMetrics summarizes a prompt's status derived from standup_entries.
type PromptMetrics struct {
	EntryCount          int32  `json:"entryCount"`
	LastEntryDate       string `json:"lastEntryDate"`
	ParticipationBps30d int64  `json:"participationBps30d"`
}

// TeamSummary is returned inside the /overview endpoint.
type TeamSummary struct {
	Name               string  `json:"name"`
	UID                string  `json:"uid"`
	DisplayName        string  `json:"displayName"`
	Slug               string  `json:"slug"`
	Timezone           string  `json:"timezone"`
	ScheduleDays       []int32 `json:"scheduleDays"`
	PromptHour         int32   `json:"promptHour"`
	LeadEmail          string  `json:"leadEmail"`
	Active             bool    `json:"active"`
	MemberCount        int32   `json:"memberCount"`
	PromptCount        int32   `json:"promptCount"`
	EntriesToday       int32   `json:"entriesToday"`
	ExpectedToday      int32   `json:"expectedToday"`
	OpenBlockerCount   int32   `json:"openBlockerCount"`
	EscalatedCount     int32   `json:"escalatedCount"`
	ParticipationBps7d int64   `json:"participationBps7d"`
	AvgMoodScoreBps    int64   `json:"avgMoodScoreBps"`
	TopStreakDays      int32   `json:"topStreakDays"`
	TodayDate          string  `json:"todayDate"`
}

// DigestTeamSection groups digest entries for one team.
type DigestTeamSection struct {
	TeamName           string  `json:"teamName"`
	DisplayName        string  `json:"displayName"`
	EntryCount         int32   `json:"entryCount"`
	OpenBlockerCount   int32   `json:"openBlockerCount"`
	AvgMoodScoreBps    int64   `json:"avgMoodScoreBps"`
	ParticipationBps   int64   `json:"participationBps"`
	Entries            []Entry `json:"entries"`
	ActiveBlockers     []Entry `json:"activeBlockers"`
}
