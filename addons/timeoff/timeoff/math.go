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

package timeoff

import (
	"fmt"
	"sort"
	"time"
)

const dateLayout = "2006-01-02"

// ParseDate parses a strict YYYY-MM-DD calendar date at UTC midnight.
func ParseDate(s string) (time.Time, error) {
	if len(s) != 10 {
		return time.Time{}, fmt.Errorf("%w: %q must use YYYY-MM-DD", ErrInvalidDates, s)
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q must use YYYY-MM-DD", ErrInvalidDates, s)
	}
	return t.UTC(), nil
}

// FormatDate formats a time as YYYY-MM-DD in UTC.
func FormatDate(t time.Time) string {
	return t.UTC().Format(dateLayout)
}

// TodayUTC returns today's calendar date at UTC midnight.
func TodayUTC(now time.Time) time.Time {
	u := now.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

// HolidaySet builds a lookup map from validated YYYY-MM-DD holiday strings.
func HolidaySet(holidays []string) map[string]struct{} {
	set := make(map[string]struct{}, len(holidays))
	for _, h := range holidays {
		if t, err := ParseDate(h); err == nil {
			set[FormatDate(t)] = struct{}{}
		}
	}
	return set
}

// WorkingDays returns the exact integer count of working days (Mon-Fri)
// between start and end inclusive, excluding dates in holidays.
func WorkingDays(start, end time.Time, holidays []string) (int32, error) {
	s := TodayUTC(start)
	e := TodayUTC(end)
	if e.Before(s) {
		return 0, fmt.Errorf("%w: endDate %s must be on or after startDate %s", ErrInvalidDates, FormatDate(e), FormatDate(s))
	}
	hset := HolidaySet(holidays)
	var days int32
	for d := s; !d.After(e); d = d.AddDate(0, 0, 1) {
		wd := d.Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			continue
		}
		if _, isHoliday := hset[FormatDate(d)]; isHoliday {
			continue
		}
		days++
	}
	return days, nil
}

// WorkingHours computes exact integer hours for a date range. When
// overrideHours is 0, returns workingDays * 8. When overrideHours > 0,
// validates it is within [1, workingDays*8] so partial/half days are allowed
// while weekend/holiday-only or inflated requests are rejected.
func WorkingHours(start, end time.Time, holidays []string, overrideHours int32) (int32, error) {
	days, err := WorkingDays(start, end, holidays)
	if err != nil {
		return 0, err
	}
	if days == 0 {
		return 0, fmt.Errorf("%w: selected date range contains no working days", ErrInvalidDates)
	}
	maxHours := days * HoursPerWorkingDay
	if overrideHours < 0 {
		return 0, fmt.Errorf("%w: hours must be positive", ErrInvalidInput)
	}
	if overrideHours == 0 {
		return maxHours, nil
	}
	if overrideHours > maxHours {
		return 0, fmt.Errorf("%w: hours (%d) exceeds working-day capacity (%d) for %d working days", ErrInvalidInput, overrideHours, maxHours, days)
	}
	return overrideHours, nil
}

// ComputeBalance computes exact integer available hours:
// available = starting + accrued + adjusted - used - pending.
func ComputeBalance(startingHours, accruedHours int32, totals EmployeeTotals) BalanceSummary {
	available := startingHours + accruedHours + totals.AdjustedHours - totals.UsedHours - totals.PendingHours
	return BalanceSummary{
		StartingHours:        startingHours,
		AccruedHours:         accruedHours,
		AdjustedHours:        totals.AdjustedHours,
		UsedHours:            totals.UsedHours,
		PendingHours:         totals.PendingHours,
		AvailableHours:       available,
		PendingRequestCount:  totals.PendingRequestCount,
		UpcomingRequestCount: totals.UpcomingRequestCount,
	}
}

// DateRangesOverlap reports whether inclusive ranges [aStart, aEnd] and
// [bStart, bEnd] share at least one calendar day.
func DateRangesOverlap(aStart, aEnd, bStart, bEnd time.Time) bool {
	as, ae := TodayUTC(aStart), TodayUTC(aEnd)
	bs, be := TodayUTC(bStart), TodayUTC(bEnd)
	return !as.After(be) && !ae.Before(bs)
}

// NoticeDaysRemaining returns whole calendar days between today and startDate.
func NoticeDaysRemaining(now, start time.Time) int32 {
	t := TodayUTC(now)
	s := TodayUTC(start)
	diff := s.Sub(t)
	return int32(diff / (24 * time.Hour))
}

// DetectDepartmentConflicts computes the maximum simultaneous OOO headcount
// per department across [from, to] inclusive, flagging days with count >= threshold.
// If threshold <= 0, defaults to 2.
func DetectDepartmentConflicts(entries []CalendarEntry, from, to time.Time, threshold int) []DepartmentConflict {
	if threshold <= 0 {
		threshold = 2
	}
	start := TodayUTC(from)
	end := TodayUTC(to)
	if end.Before(start) {
		return []DepartmentConflict{}
	}

	type parsedEntry struct {
		dept  string
		emp   string
		start time.Time
		end   time.Time
	}
	deptSet := map[string]struct{}{}
	parsed := make([]parsedEntry, 0, len(entries))
	for _, e := range entries {
		if e.Status != StatusApproved && e.Status != StatusPending {
			continue
		}
		es, err1 := ParseDate(e.StartDate)
		ee, err2 := ParseDate(e.EndDate)
		if err1 != nil || err2 != nil {
			continue
		}
		if !DateRangesOverlap(es, ee, start, end) {
			continue
		}
		deptSet[e.Department] = struct{}{}
		parsed = append(parsed, parsedEntry{
			dept:  e.Department,
			emp:   e.EmployeeName,
			start: es,
			end:   ee,
		})
	}

	depts := make([]string, 0, len(deptSet))
	for d := range deptSet {
		depts = append(depts, d)
	}
	sort.Strings(depts)

	out := make([]DepartmentConflict, 0, len(depts))
	for _, dept := range depts {
		dc := DepartmentConflict{
			Department:   dept,
			ConflictDays: []ConflictDay{},
		}
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			// Skip weekends for office coverage conflict detection.
			if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
				continue
			}
			empSet := map[string]struct{}{}
			for _, pe := range parsed {
				if pe.dept != dept {
					continue
				}
				if !day.Before(pe.start) && !day.After(pe.end) {
					empSet[pe.emp] = struct{}{}
				}
			}
			count := len(empSet)
			if count > dc.MaxConcurrent {
				dc.MaxConcurrent = count
				dc.PeakDate = FormatDate(day)
			}
			if count >= threshold {
				emps := make([]string, 0, count)
				for name := range empSet {
					emps = append(emps, name)
				}
				sort.Strings(emps)
				dc.ConflictDays = append(dc.ConflictDays, ConflictDay{
					Date:      FormatDate(day),
					Count:     count,
					Employees: emps,
				})
				dc.HasConflict = true
			}
		}
		out = append(out, dc)
	}
	return out
}
