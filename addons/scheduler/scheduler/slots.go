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

// Package scheduler implements conflict-free slot generation, transactional
// double-booking prevention, booking lifecycle operations, and workspace-scoped
// Postgres persistence for the scheduler add-on.
package scheduler

import (
	"fmt"
	"sort"
	"strings"
	"time"

	schedulerv1alpha1 "github.com/railgrid/addon-samples/addons/scheduler/apis/v1alpha1"
)

// Slot is a single bookable interval returned by GenerateSlots.
type Slot struct {
	StartsAt     time.Time `json:"startsAt"`
	EndsAt       time.Time `json:"endsAt"`
	DisplayStart string    `json:"displayStart"`
	DisplayEnd   string    `json:"displayEnd"`
	Date         string    `json:"date"`
	Timezone     string    `json:"timezone"`
}

// SlotOptions configures GenerateSlots.
type SlotOptions struct {
	Schedule      *schedulerv1alpha1.AvailabilitySchedule
	EventType     *schedulerv1alpha1.EventType
	StartDate     time.Time
	Days          int
	GuestTimezone string
	Now           time.Time
	Existing      []Booking
}

// IntervalOverlaps returns true iff [aStart, aEnd) and [bStart, bEnd) overlap:
// !(aEnd <= bStart || aStart >= bEnd).
func IntervalOverlaps(aStart, aEnd, bStart, bEnd time.Time) bool {
	return !(aEnd.Compare(bStart) <= 0 || aStart.Compare(bEnd) >= 0)
}

// LoadTimezone resolves an IANA timezone name, defaulting empty strings to UTC.
func LoadTimezone(name string) (*time.Location, string, error) {
	tz := strings.TrimSpace(name)
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, "", fmt.Errorf("invalid IANA timezone %q: %w", tz, err)
	}
	return loc, tz, nil
}

// ValidateSchedule verifies the schedule timezone, windows, and blocked dates.
func ValidateSchedule(sched *schedulerv1alpha1.AvailabilitySchedule) error {
	if sched == nil {
		return fmt.Errorf("availability schedule is required")
	}
	if _, _, err := LoadTimezone(sched.Spec.Timezone); err != nil {
		return err
	}
	for i, w := range sched.Spec.Windows {
		if w.DayOfWeek < 0 || w.DayOfWeek > 6 {
			return fmt.Errorf("window %d has invalid dayOfWeek %d (must be 0..6)", i, w.DayOfWeek)
		}
		if w.StartMinute < 0 || w.StartMinute > 1439 {
			return fmt.Errorf("window %d has invalid startMinute %d (must be 0..1439)", i, w.StartMinute)
		}
		if w.EndMinute < 1 || w.EndMinute > 1440 || w.EndMinute <= w.StartMinute {
			return fmt.Errorf("window %d has invalid endMinute %d (must be > startMinute and <= 1440)", i, w.EndMinute)
		}
	}
	for i, d := range sched.Spec.BlockedDates {
		if _, err := time.Parse("2006-01-02", strings.TrimSpace(d)); err != nil {
			return fmt.Errorf("blockedDates[%d] %q must be YYYY-MM-DD", i, d)
		}
	}
	return nil
}

// WeeklyMinutes sums all valid recurring availability window minutes.
func WeeklyMinutes(sched *schedulerv1alpha1.AvailabilitySchedule) int64 {
	if sched == nil {
		return 0
	}
	var total int64
	for _, w := range sched.Spec.Windows {
		if w.DayOfWeek >= 0 && w.DayOfWeek <= 6 && w.StartMinute >= 0 && w.EndMinute <= 1440 && w.EndMinute > w.StartMinute {
			total += int64(w.EndMinute - w.StartMinute)
		}
	}
	return total
}

// WeeklyHours computes total recurring weekly hours rounded to whole hours.
func WeeklyHours(sched *schedulerv1alpha1.AvailabilitySchedule) int64 {
	mins := WeeklyMinutes(sched)
	if mins <= 0 {
		return 0
	}
	return (mins + 30) / 60
}

// hostDateKey returns YYYY-MM-DD for t in loc.
func hostDateKey(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("2006-01-02")
}

// isWithinSchedule reports whether [startsAt, endsAt) lies completely inside
// one of the schedule's availability windows and is not on a blocked date.
func isWithinSchedule(sched *schedulerv1alpha1.AvailabilitySchedule, startsAt, endsAt time.Time) (bool, error) {
	if sched == nil {
		return true, nil
	}
	hostLoc, _, err := LoadTimezone(sched.Spec.Timezone)
	if err != nil {
		return false, err
	}
	localStart := startsAt.In(hostLoc)
	localEnd := endsAt.In(hostLoc)
	dateKey := localStart.Format("2006-01-02")
	for _, bd := range sched.Spec.BlockedDates {
		if strings.TrimSpace(bd) == dateKey {
			return false, nil
		}
	}
	// Bookings must fit inside a single host calendar day window.
	if localEnd.Format("2006-01-02") != dateKey {
		// Allow ending exactly at midnight 00:00 of the next day (EndMinute == 1440).
		nextDayMidnight := time.Date(localStart.Year(), localStart.Month(), localStart.Day()+1, 0, 0, 0, 0, hostLoc)
		if !localEnd.Equal(nextDayMidnight) {
			return false, nil
		}
	}
	weekday := int(localStart.Weekday())
	for _, w := range sched.Spec.Windows {
		if w.DayOfWeek != weekday {
			continue
		}
		wStart := time.Date(localStart.Year(), localStart.Month(), localStart.Day(), w.StartMinute/60, w.StartMinute%60, 0, 0, hostLoc)
		wEnd := time.Date(localStart.Year(), localStart.Month(), localStart.Day(), w.EndMinute/60, w.EndMinute%60, 0, 0, hostLoc)
		if !localStart.Before(wStart) && !localEnd.After(wEnd) {
			return true, nil
		}
	}
	return false, nil
}

// GenerateSlots converts host IANA availability windows into concrete UTC
// bookable slots formatted in the guest timezone. It skips blockedDates,
// past slots, slots violating bufferBeforeMinutes/bufferAfterMinutes around
// existing non-cancelled bookings, and days that have reached maxPerDay.
func GenerateSlots(opts SlotOptions) ([]Slot, error) {
	if opts.Schedule == nil || opts.EventType == nil {
		return nil, fmt.Errorf("schedule and eventType are required")
	}
	if err := ValidateSchedule(opts.Schedule); err != nil {
		return nil, err
	}
	if !opts.EventType.Spec.Active {
		return []Slot{}, nil
	}
	durationMin := opts.EventType.Spec.DurationMinutes
	if durationMin <= 0 {
		durationMin = 30
	}
	bufBefore := time.Duration(max(0, opts.EventType.Spec.BufferBeforeMinutes)) * time.Minute
	bufAfter := time.Duration(max(0, opts.EventType.Spec.BufferAfterMinutes)) * time.Minute
	maxPerDay := opts.EventType.Spec.MaxPerDay
	duration := time.Duration(durationMin) * time.Minute

	days := opts.Days
	if days <= 0 {
		days = 7
	}
	if days > 14 {
		days = 14
	}

	hostLoc, _, err := LoadTimezone(opts.Schedule.Spec.Timezone)
	if err != nil {
		return nil, err
	}
	guestLoc, guestTZ, err := LoadTimezone(opts.GuestTimezone)
	if err != nil {
		return nil, err
	}
	now := opts.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	startDate := opts.StartDate
	if startDate.IsZero() {
		startDate = now.In(hostLoc)
	}
	// Anchor start date as calendar date in host timezone.
	anchor := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, hostLoc)

	blocked := make(map[string]struct{}, len(opts.Schedule.Spec.BlockedDates))
	for _, d := range opts.Schedule.Spec.BlockedDates {
		if trimmed := strings.TrimSpace(d); trimmed != "" {
			blocked[trimmed] = struct{}{}
		}
	}

	windowsByDay := make(map[int][]schedulerv1alpha1.AvailabilityWindow)
	for _, w := range opts.Schedule.Spec.Windows {
		windowsByDay[w.DayOfWeek] = append(windowsByDay[w.DayOfWeek], w)
	}
	for day := range windowsByDay {
		sort.Slice(windowsByDay[day], func(i, j int) bool {
			if windowsByDay[day][i].StartMinute != windowsByDay[day][j].StartMinute {
				return windowsByDay[day][i].StartMinute < windowsByDay[day][j].StartMinute
			}
			return windowsByDay[day][i].EndMinute < windowsByDay[day][j].EndMinute
		})
	}

	// Build buffered busy intervals and per-day event-type counts from non-cancelled bookings.
	type busySpan struct {
		start time.Time
		end   time.Time
	}
	var busy []busySpan
	dayCounts := make(map[string]int)
	etUID := string(opts.EventType.UID)
	etName := opts.EventType.Name
	for _, b := range opts.Existing {
		if b.Status == StatusCancelled {
			continue
		}
		bStart := b.StartsAt.UTC().Add(-time.Duration(max(0, b.BufferBeforeMin)) * time.Minute)
		bEnd := b.EndsAt.UTC().Add(time.Duration(max(0, b.BufferAfterMin)) * time.Minute)
		busy = append(busy, busySpan{start: bStart, end: bEnd})

		sameEventType := (etUID != "" && b.EventTypeUID == etUID) || (etUID == "" && b.EventTypeName == etName) || (b.EventTypeName == etName && etName != "")
		if sameEventType {
			dayCounts[hostDateKey(b.StartsAt, hostLoc)]++
		}
	}

	slots := []Slot{}
	seen := make(map[int64]struct{})
	for offset := 0; offset < days; offset++ {
		dayLocal := anchor.AddDate(0, 0, offset)
		dateKey := dayLocal.Format("2006-01-02")
		if _, isBlocked := blocked[dateKey]; isBlocked {
			continue
		}
		if maxPerDay > 0 && dayCounts[dateKey] >= maxPerDay {
			continue
		}
		wins := windowsByDay[int(dayLocal.Weekday())]
		for _, w := range wins {
			wStart := time.Date(dayLocal.Year(), dayLocal.Month(), dayLocal.Day(), w.StartMinute/60, w.StartMinute%60, 0, 0, hostLoc)
			wEnd := time.Date(dayLocal.Year(), dayLocal.Month(), dayLocal.Day(), w.EndMinute/60, w.EndMinute%60, 0, 0, hostLoc)
			for cand := wStart; !cand.Add(duration).After(wEnd); cand = cand.Add(duration) {
				slotStart := cand.UTC()
				slotEnd := slotStart.Add(duration)
				if !slotStart.After(now) {
					continue
				}
				if _, dup := seen[slotStart.Unix()]; dup {
					continue
				}
				candEffStart := slotStart.Add(-bufBefore)
				candEffEnd := slotEnd.Add(bufAfter)
				conflict := false
				for _, span := range busy {
					if IntervalOverlaps(candEffStart, candEffEnd, span.start, span.end) {
						conflict = true
						break
					}
				}
				if conflict {
					continue
				}
				seen[slotStart.Unix()] = struct{}{}
				guestStart := slotStart.In(guestLoc)
				guestEnd := slotEnd.In(guestLoc)
				slots = append(slots, Slot{
					StartsAt:     slotStart,
					EndsAt:       slotEnd,
					DisplayStart: guestStart.Format("2006-01-02 15:04 MST"),
					DisplayEnd:   guestEnd.Format("15:04 MST"),
					Date:         guestStart.Format("2006-01-02"),
					Timezone:     guestTZ,
				})
			}
		}
	}

	sort.Slice(slots, func(i, j int) bool {
		return slots[i].StartsAt.Before(slots[j].StartsAt)
	})
	return slots, nil
}
