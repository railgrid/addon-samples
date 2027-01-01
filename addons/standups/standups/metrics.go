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

package standups

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	standupsv1alpha1 "github.com/railgrid/addon-samples/addons/standups/apis/v1alpha1"
)

// DateLayout is the canonical YYYY-MM-DD format used for entry_date.
const DateLayout = "2006-01-02"

// DefaultScheduleDays is Monday through Friday (ISO weekday 1..5).
var DefaultScheduleDays = []int32{1, 2, 3, 4, 5}

// LoadTeamLocation loads an IANA timezone name, falling back to UTC on error or empty input.
func LoadTeamLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

// DateOnly normalizes a year/month/day into a UTC midnight time value.
func DateOnly(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// ParseDate parses a YYYY-MM-DD date string into a UTC midnight time value.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse(DateLayout, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q must be formatted as YYYY-MM-DD", s)
	}
	return DateOnly(t.Year(), t.Month(), t.Day()), nil
}

// TodayInTZ returns the calendar date (at UTC midnight) of now in the team's IANA timezone.
func TodayInTZ(now time.Time, tz string) time.Time {
	local := now.In(LoadTeamLocation(tz))
	return DateOnly(local.Year(), local.Month(), local.Day())
}

// ISOWeekday maps Go's time.Weekday (Sun=0..Sat=6) to ISO weekday (Mon=1..Sun=7).
func ISOWeekday(w time.Weekday) int32 {
	if w == time.Sunday {
		return 7
	}
	return int32(w)
}

// NormalizedScheduleDays deduplicates, validates (1..7), and sorts schedule weekdays.
// Empty input defaults to Monday..Friday.
func NormalizedScheduleDays(days []int32) []int32 {
	seen := make(map[int32]bool, 7)
	for _, d := range days {
		if d >= 1 && d <= 7 {
			seen[d] = true
		}
	}
	if len(seen) == 0 {
		out := make([]int32, len(DefaultScheduleDays))
		copy(out, DefaultScheduleDays)
		return out
	}
	out := make([]int32, 0, len(seen))
	for d := int32(1); d <= 7; d++ {
		if seen[d] {
			out = append(out, d)
		}
	}
	return out
}

func scheduleSet(days []int32) map[int32]bool {
	norm := NormalizedScheduleDays(days)
	set := make(map[int32]bool, len(norm))
	for _, d := range norm {
		set[d] = true
	}
	return set
}

// IsScheduledDay reports whether d falls on one of scheduleDays.
func IsScheduledDay(d time.Time, scheduleDays []int32) bool {
	return scheduleSet(scheduleDays)[ISOWeekday(d.Weekday())]
}

// ScheduledDatesInWindow returns all scheduled calendar dates in the inclusive
// window ending on endDate of length windowDays (e.g. 7 or 30), sorted ascending.
func ScheduledDatesInWindow(endDate time.Time, windowDays int, scheduleDays []int32) []time.Time {
	if windowDays <= 0 {
		return nil
	}
	end := DateOnly(endDate.Year(), endDate.Month(), endDate.Day())
	set := scheduleSet(scheduleDays)
	out := make([]time.Time, 0, windowDays)
	for i := windowDays - 1; i >= 0; i-- {
		d := end.AddDate(0, 0, -i)
		if set[ISOWeekday(d.Weekday())] {
			out = append(out, d)
		}
	}
	return out
}

// ParticipationBps computes rounded basis points (0..10000) using exact integer arithmetic.
func ParticipationBps(uniqueMemberDays, expectedMemberDays int64) int64 {
	if expectedMemberDays <= 0 || uniqueMemberDays <= 0 {
		return 0
	}
	bps := (uniqueMemberDays*10000 + expectedMemberDays/2) / expectedMemberDays
	if bps > 10000 {
		return 10000
	}
	return bps
}

// AvgMoodScoreBps computes average mood in hundredths (100..500) using exact integer arithmetic.
// Returns 0 when count <= 0.
func AvgMoodScoreBps(sumMood, count int64) int64 {
	if count <= 0 || sumMood <= 0 {
		return 0
	}
	score := (sumMood*100 + count/2) / count
	if score < 100 {
		return 100
	}
	if score > 500 {
		return 500
	}
	return score
}

// ComputeStreak computes consecutive scheduled check-in days ending at today (or the
// previous scheduled day when today is scheduled and not yet submitted, so active
// streaks are not broken mid-morning before standup hour).
func ComputeStreak(entryDates map[string]bool, today time.Time, scheduleDays []int32) int32 {
	if len(entryDates) == 0 {
		return 0
	}
	set := scheduleSet(scheduleDays)
	cursor := DateOnly(today.Year(), today.Month(), today.Day())
	todayKey := cursor.Format(DateLayout)

	// If today is scheduled and submitted, start counting from today.
	// If today is scheduled and NOT submitted yet, grace-skip to the previous scheduled day.
	// If today is not scheduled, walk back to the most recent scheduled day.
	if set[ISOWeekday(cursor.Weekday())] && !entryDates[todayKey] {
		cursor = cursor.AddDate(0, 0, -1)
	}
	for guard := 0; guard < 14 && !set[ISOWeekday(cursor.Weekday())]; guard++ {
		cursor = cursor.AddDate(0, 0, -1)
	}

	var streak int32
	for guard := 0; guard < 366; guard++ {
		if !set[ISOWeekday(cursor.Weekday())] {
			cursor = cursor.AddDate(0, 0, -1)
			continue
		}
		if entryDates[cursor.Format(DateLayout)] {
			streak++
			cursor = cursor.AddDate(0, 0, -1)
			continue
		}
		break
	}
	return streak
}

// BlockerAgeHours returns the whole-hour age of a blocker since submittedAt (minimum 0).
func BlockerAgeHours(submittedAt, now time.Time) int64 {
	if now.Before(submittedAt) {
		return 0
	}
	return int64(now.Sub(submittedAt) / time.Hour)
}

// BlockerResolutionHours returns the whole hours elapsed between submittedAt and resolvedAt.
func BlockerResolutionHours(submittedAt time.Time, resolvedAt *time.Time) int64 {
	if resolvedAt == nil || resolvedAt.Before(submittedAt) {
		return 0
	}
	return int64(resolvedAt.Sub(submittedAt) / time.Hour)
}

// ComputeMemberMetrics calculates per-member participation, streaks, mood, and blocker counts.
// Entries should include at least the past 30 days (and older entries if longer streaks exist).
func ComputeMemberMetrics(members []standupsv1alpha1.TeamMember, entries []Entry, today time.Time, scheduleDays []int32) []MemberMetrics {
	todayDate := DateOnly(today.Year(), today.Month(), today.Day())
	todayStr := todayDate.Format(DateLayout)

	sched7 := ScheduledDatesInWindow(todayDate, 7, scheduleDays)
	sched30 := ScheduledDatesInWindow(todayDate, 30, scheduleDays)
	set7 := make(map[string]bool, len(sched7))
	for _, d := range sched7 {
		set7[d.Format(DateLayout)] = true
	}
	set30 := make(map[string]bool, len(sched30))
	for _, d := range sched30 {
		set30[d.Format(DateLayout)] = true
	}

	type acc struct {
		name         string
		role         string
		datesAll     map[string]bool
		dates7       map[string]bool
		dates30      map[string]bool
		moodSum7     int64
		moodCnt7     int64
		moodSumAll   int64
		moodCntAll   int64
		openBlockers int32
		lastDate     string
	}
	byEmail := make(map[string]*acc, len(members))
	order := make([]string, 0, len(members))
	for _, m := range members {
		email := strings.ToLower(strings.TrimSpace(m.Email))
		if email == "" {
			continue
		}
		if _, ok := byEmail[email]; !ok {
			byEmail[email] = &acc{
				name:     m.Name,
				role:     m.Role,
				datesAll: map[string]bool{},
				dates7:   map[string]bool{},
				dates30:  map[string]bool{},
			}
			order = append(order, email)
		}
	}
	// Include ad-hoc submitters who are not currently in the roster.
	for _, e := range entries {
		email := strings.ToLower(strings.TrimSpace(e.AuthorEmail))
		if email == "" {
			continue
		}
		a, ok := byEmail[email]
		if !ok {
			a = &acc{
				name:     e.AuthorName,
				role:     "Contributor",
				datesAll: map[string]bool{},
				dates7:   map[string]bool{},
				dates30:  map[string]bool{},
			}
			byEmail[email] = a
			order = append(order, email)
		}
		if a.name == "" && e.AuthorName != "" {
			a.name = e.AuthorName
		}
		a.datesAll[e.EntryDate] = true
		if set7[e.EntryDate] {
			a.dates7[e.EntryDate] = true
			if e.Mood >= 1 && e.Mood <= 5 {
				a.moodSum7 += int64(e.Mood)
				a.moodCnt7++
			}
		}
		if set30[e.EntryDate] {
			a.dates30[e.EntryDate] = true
		}
		if e.Mood >= 1 && e.Mood <= 5 {
			a.moodSumAll += int64(e.Mood)
			a.moodCntAll++
		}
		if e.HasBlocker && (e.BlockerStatus == BlockerOpen || e.BlockerStatus == BlockerEscalated) {
			a.openBlockers++
		}
		if e.EntryDate > a.lastDate {
			a.lastDate = e.EntryDate
		}
	}

	expected7 := int32(len(sched7))
	expected30 := int32(len(sched30))
	out := make([]MemberMetrics, 0, len(order))
	for _, email := range order {
		a := byEmail[email]
		mSum, mCnt := a.moodSum7, a.moodCnt7
		if mCnt == 0 {
			mSum, mCnt = a.moodSumAll, a.moodCntAll
		}
		out = append(out, MemberMetrics{
			Name:                a.name,
			Email:               email,
			Role:                a.role,
			SubmittedToday:      a.datesAll[todayStr],
			StreakDays:          ComputeStreak(a.datesAll, todayDate, scheduleDays),
			Entries7d:           int32(len(a.dates7)),
			ExpectedDays7d:      expected7,
			ParticipationBps7d:  ParticipationBps(int64(len(a.dates7)), int64(expected7)),
			Entries30d:          int32(len(a.dates30)),
			ExpectedDays30d:     expected30,
			ParticipationBps30d: ParticipationBps(int64(len(a.dates30)), int64(expected30)),
			AvgMoodScoreBps:     AvgMoodScoreBps(mSum, mCnt),
			OpenBlockers:        a.openBlockers,
			LastEntryDate:       a.lastDate,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StreakDays != out[j].StreakDays {
			return out[i].StreakDays > out[j].StreakDays
		}
		if out[i].ParticipationBps7d != out[j].ParticipationBps7d {
			return out[i].ParticipationBps7d > out[j].ParticipationBps7d
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ComputeTeamMetrics computes team-level status fields from its roster and entries.
func ComputeTeamMetrics(members []standupsv1alpha1.TeamMember, entries []Entry, today time.Time, scheduleDays []int32) TeamMetrics {
	todayDate := DateOnly(today.Year(), today.Month(), today.Day())
	todayStr := todayDate.Format(DateLayout)
	sched7 := ScheduledDatesInWindow(todayDate, 7, scheduleDays)
	set7 := make(map[string]bool, len(sched7))
	for _, d := range sched7 {
		set7[d.Format(DateLayout)] = true
	}

	rosterEmails := make(map[string]bool, len(members))
	for _, m := range members {
		if email := strings.ToLower(strings.TrimSpace(m.Email)); email != "" {
			rosterEmails[email] = true
		}
	}
	memberCount := int32(len(rosterEmails))
	if memberCount == 0 {
		memberCount = int32(len(members))
	}

	todayAuthors := map[string]bool{}
	unique7d := map[string]bool{}
	var moodSum7, moodCnt7 int64
	var openCount, escalatedCount int32

	for _, e := range entries {
		email := strings.ToLower(strings.TrimSpace(e.AuthorEmail))
		if e.EntryDate == todayStr && email != "" {
			todayAuthors[email] = true
		}
		if set7[e.EntryDate] {
			if email != "" && (len(rosterEmails) == 0 || rosterEmails[email]) {
				unique7d[email+"|"+e.EntryDate] = true
			}
			if e.Mood >= 1 && e.Mood <= 5 {
				moodSum7 += int64(e.Mood)
				moodCnt7++
			}
		}
		if e.HasBlocker {
			switch e.BlockerStatus {
			case BlockerOpen:
				openCount++
			case BlockerEscalated:
				escalatedCount++
			}
		}
	}

	var expectedToday int32
	if IsScheduledDay(todayDate, scheduleDays) {
		expectedToday = memberCount
	}
	expectedMemberDays7d := int64(memberCount) * int64(len(sched7))

	return TeamMetrics{
		MemberCount:        memberCount,
		EntriesToday:       int32(len(todayAuthors)),
		ExpectedToday:      expectedToday,
		OpenBlockerCount:   openCount + escalatedCount,
		EscalatedCount:     escalatedCount,
		ParticipationBps7d: ParticipationBps(int64(len(unique7d)), expectedMemberDays7d),
		AvgMoodScoreBps:    AvgMoodScoreBps(moodSum7, moodCnt7),
	}
}

// ComputePromptMetrics calculates prompt-level counts and 30-day participation bps.
func ComputePromptMetrics(memberCount int32, entries []Entry, today time.Time, scheduleDays []int32) PromptMetrics {
	todayDate := DateOnly(today.Year(), today.Month(), today.Day())
	sched30 := ScheduledDatesInWindow(todayDate, 30, scheduleDays)
	set30 := make(map[string]bool, len(sched30))
	for _, d := range sched30 {
		set30[d.Format(DateLayout)] = true
	}

	unique30 := map[string]bool{}
	var lastDate string
	for _, e := range entries {
		if e.EntryDate > lastDate {
			lastDate = e.EntryDate
		}
		if set30[e.EntryDate] {
			email := strings.ToLower(strings.TrimSpace(e.AuthorEmail))
			if email != "" {
				unique30[email+"|"+e.EntryDate] = true
			}
		}
	}
	expected30 := int64(memberCount) * int64(len(sched30))
	return PromptMetrics{
		EntryCount:          int32(len(entries)),
		LastEntryDate:       lastDate,
		ParticipationBps30d: ParticipationBps(int64(len(unique30)), expected30),
	}
}

// FormatBpsPercent formats basis points (e.g. 8571 -> "85.7%") using exact integer math.
func FormatBpsPercent(bps int64) string {
	if bps < 0 {
		bps = 0
	}
	tenths := (bps + 5) / 10
	return fmt.Sprintf("%d.%d%%", tenths/10, tenths%10)
}

// FormatMoodHundredths formats mood hundredths (e.g. 420 -> "4.20") using exact integer math.
func FormatMoodHundredths(hundredths int64) string {
	if hundredths <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100)
}

// FormatMarkdownDigest renders a clean, emoji-free Markdown summary for a date range.
func FormatMarkdownDigest(fromDate, toDate string, sections []DigestTeamSection) string {
	var b strings.Builder
	var totalEntries, totalBlockers int32
	var moodSum, moodCnt int64
	for _, s := range sections {
		totalEntries += s.EntryCount
		totalBlockers += s.OpenBlockerCount
		for _, e := range s.Entries {
			if e.Mood >= 1 && e.Mood <= 5 {
				moodSum += int64(e.Mood)
				moodCnt++
			}
		}
	}
	fmt.Fprintf(&b, "# Standup Digest (%s to %s)\n\n", fromDate, toDate)
	fmt.Fprintf(&b, "- **Teams**: %d\n", len(sections))
	fmt.Fprintf(&b, "- **Check-ins**: %d\n", totalEntries)
	fmt.Fprintf(&b, "- **Active blockers**: %d\n", totalBlockers)
	fmt.Fprintf(&b, "- **Average mood**: %s / 5\n\n", FormatMoodHundredths(AvgMoodScoreBps(moodSum, moodCnt)))

	if len(sections) == 0 {
		b.WriteString("No standup entries recorded in this date range.\n")
		return b.String()
	}

	for _, s := range sections {
		fmt.Fprintf(&b, "## %s (`%s`)\n\n", s.DisplayName, s.TeamName)
		fmt.Fprintf(&b, "Entries: %d | Participation: %s | Avg mood: %s / 5 | Active blockers: %d\n\n",
			s.EntryCount, FormatBpsPercent(s.ParticipationBps), FormatMoodHundredths(s.AvgMoodScoreBps), s.OpenBlockerCount)

		if len(s.ActiveBlockers) > 0 {
			b.WriteString("### Active Blockers\n\n")
			for _, bl := range s.ActiveBlockers {
				owner := bl.BlockerOwner
				if owner == "" {
					owner = "unassigned"
				}
				fmt.Fprintf(&b, "- **[%s]** %s (%s, %s, owner: %s)\n",
					strings.ToUpper(bl.BlockerStatus), oneLine(bl.BlockerText), bl.AuthorName, bl.EntryDate, owner)
			}
			b.WriteString("\n")
		}

		if len(s.Entries) > 0 {
			b.WriteString("### Check-ins\n\n")
			for _, e := range s.Entries {
				fmt.Fprintf(&b, "- **%s** (%s, mood %d/5)\n", e.AuthorName, e.EntryDate, e.Mood)
				if e.Yesterday != "" {
					fmt.Fprintf(&b, "  - Yesterday: %s\n", oneLine(e.Yesterday))
				}
				if e.Today != "" {
					fmt.Fprintf(&b, "  - Today: %s\n", oneLine(e.Today))
				}
				if e.HasBlocker && e.BlockerText != "" {
					fmt.Fprintf(&b, "  - Blocker (%s): %s\n", e.BlockerStatus, oneLine(e.BlockerText))
				}
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String()) + "\n"
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// SanitizeCSVCell defends against spreadsheet formula injection (CWE-1236) by
// prefixing values beginning with =, +, -, @, tab, or carriage return with a
// single quote so Excel/Sheets/LibreOffice treat them as literal text.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// FormatCSV encodes standup entries as RFC 4180 CSV with CWE-1236 formula neutralization.
func FormatCSV(entries []Entry) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"id", "entry_date", "team_name", "prompt_name", "author_name", "author_email",
		"mood", "yesterday", "today", "has_blocker", "blocker_status", "blocker_owner",
		"blocker_text", "blocker_resolution", "submitted_at", "updated_at",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, e := range entries {
		row := []string{
			SanitizeCSVCell(e.ID),
			SanitizeCSVCell(e.EntryDate),
			SanitizeCSVCell(e.TeamName),
			SanitizeCSVCell(e.PromptName),
			SanitizeCSVCell(e.AuthorName),
			SanitizeCSVCell(e.AuthorEmail),
			strconv.Itoa(int(e.Mood)),
			SanitizeCSVCell(e.Yesterday),
			SanitizeCSVCell(e.Today),
			strconv.FormatBool(e.HasBlocker),
			SanitizeCSVCell(e.BlockerStatus),
			SanitizeCSVCell(e.BlockerOwner),
			SanitizeCSVCell(e.BlockerText),
			SanitizeCSVCell(e.BlockerResolution),
			e.SubmittedAt.UTC().Format(time.RFC3339),
			e.UpdatedAt.UTC().Format(time.RFC3339),
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
