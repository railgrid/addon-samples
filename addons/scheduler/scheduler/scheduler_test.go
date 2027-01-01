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

package scheduler_test

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/lib/pq"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	schedulerv1alpha1 "github.com/railgrid/addon-samples/addons/scheduler/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/scheduler/migrations"
	"github.com/railgrid/addon-samples/addons/scheduler/scheduler"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func testSchedule(name, host, tz string, windows []schedulerv1alpha1.AvailabilityWindow, blocked ...string) *schedulerv1alpha1.AvailabilitySchedule {
	return &schedulerv1alpha1.AvailabilitySchedule{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: schedulerv1alpha1.AvailabilityScheduleSpec{
			DisplayName:  name,
			HostEmail:    host,
			Timezone:     tz,
			Windows:      windows,
			BlockedDates: blocked,
		},
	}
}

func testEventType(name, uid, host, schedRef string, duration, bufBefore, bufAfter, maxPerDay int) *schedulerv1alpha1.EventType {
	return &schedulerv1alpha1.EventType{
		ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID(uid)},
		Spec: schedulerv1alpha1.EventTypeSpec{
			Title:               name,
			Slug:                name,
			ScheduleRef:         schedRef,
			HostEmail:           host,
			DurationMinutes:     duration,
			BufferBeforeMinutes: bufBefore,
			BufferAfterMinutes:  bufAfter,
			MaxPerDay:           maxPerDay,
			LocationType:        "video",
			Active:              true,
			ColorToken:          "accent",
		},
	}
}

func TestIntervalOverlaps(t *testing.T) {
	base := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		aS   int
		aE   int
		bS   int
		bE   int
		want bool
	}{
		{"identical", 0, 30, 0, 30, true},
		{"partial overlap", 0, 30, 15, 45, true},
		{"contained", 0, 60, 15, 30, true},
		{"adjacent after", 0, 30, 30, 60, false},
		{"adjacent before", 30, 60, 0, 30, false},
		{"disjoint", 0, 30, 60, 90, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := scheduler.IntervalOverlaps(
				base.Add(time.Duration(tc.aS)*time.Minute),
				base.Add(time.Duration(tc.aE)*time.Minute),
				base.Add(time.Duration(tc.bS)*time.Minute),
				base.Add(time.Duration(tc.bE)*time.Minute),
			)
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWeeklyHoursAndValidation(t *testing.T) {
	var wins []schedulerv1alpha1.AvailabilityWindow
	for d := 1; d <= 5; d++ {
		wins = append(wins, schedulerv1alpha1.AvailabilityWindow{DayOfWeek: d, StartMinute: 9 * 60, EndMinute: 17 * 60})
	}
	sched := testSchedule("work-hours", "alice@example.com", "America/Los_Angeles", wins, "2027-01-06")
	if err := scheduler.ValidateSchedule(sched); err != nil {
		t.Fatalf("expected valid schedule, got %v", err)
	}
	if got := scheduler.WeeklyHours(sched); got != 40 {
		t.Fatalf("WeeklyHours = %d, want 40", got)
	}

	badTZ := testSchedule("bad-tz", "alice@example.com", "Mars/Olympus_Mons", wins)
	if err := scheduler.ValidateSchedule(badTZ); err == nil {
		t.Fatal("expected invalid timezone error")
	}
	badWin := testSchedule("bad-win", "alice@example.com", "UTC", []schedulerv1alpha1.AvailabilityWindow{
		{DayOfWeek: 1, StartMinute: 600, EndMinute: 540},
	})
	if err := scheduler.ValidateSchedule(badWin); err == nil {
		t.Fatal("expected invalid window error")
	}
}

func TestGenerateSlots_TimezoneBlockedAndPast(t *testing.T) {
	// Monday 2027-01-04 (standard time: PST = UTC-8).
	laLoc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	sched := testSchedule("la-work", "host@example.com", "America/Los_Angeles", []schedulerv1alpha1.AvailabilityWindow{
		{DayOfWeek: int(time.Monday), StartMinute: 9 * 60, EndMinute: 11 * 60},  // 17:00-19:00 UTC
		{DayOfWeek: int(time.Tuesday), StartMinute: 9 * 60, EndMinute: 11 * 60}, // blocked
	}, "2027-01-05")
	et := testEventType("intro-30", "uid-intro", "host@example.com", "la-work", 30, 0, 0, 0)

	startDate := time.Date(2027, 1, 4, 0, 0, 0, 0, laLoc)
	// Set Now to 09:15 LA (17:15 UTC) so 09:00 slot is in the past and skipped.
	now := time.Date(2027, 1, 4, 9, 15, 0, 0, laLoc).UTC()

	slots, err := scheduler.GenerateSlots(scheduler.SlotOptions{
		Schedule:      sched,
		EventType:     et,
		StartDate:     startDate,
		Days:          2,
		GuestTimezone: "America/New_York", // EST = UTC-5 (+3h from LA)
		Now:           now,
	})
	if err != nil {
		t.Fatalf("GenerateSlots failed: %v", err)
	}
	// Monday has 09:00 (past), 09:30, 10:00, 10:30 => 3 slots. Tuesday is blocked => 0 slots.
	if len(slots) != 3 {
		t.Fatalf("got %d slots (%+v), want 3", len(slots), slots)
	}
	wantFirstUTC := time.Date(2027, 1, 4, 17, 30, 0, 0, time.UTC)
	if !slots[0].StartsAt.Equal(wantFirstUTC) {
		t.Fatalf("first slot UTC = %s, want %s", slots[0].StartsAt, wantFirstUTC)
	}
	if !strings.Contains(slots[0].DisplayStart, "12:30 EST") {
		t.Fatalf("first slot DisplayStart = %q, want 12:30 EST", slots[0].DisplayStart)
	}

	// Inactive event type yields zero slots.
	et.Spec.Active = false
	inactiveSlots, err := scheduler.GenerateSlots(scheduler.SlotOptions{
		Schedule:      sched,
		EventType:     et,
		StartDate:     startDate,
		Days:          2,
		GuestTimezone: "UTC",
		Now:           now,
	})
	if err != nil || len(inactiveSlots) != 0 {
		t.Fatalf("inactive slots = %d, err = %v; want 0", len(inactiveSlots), err)
	}
}

func TestGenerateSlots_BuffersAndMaxPerDay(t *testing.T) {
	sched := testSchedule("utc-sched", "host@example.com", "UTC", []schedulerv1alpha1.AvailabilityWindow{
		{DayOfWeek: int(time.Monday), StartMinute: 9 * 60, EndMinute: 12 * 60},  // 09:00..12:00 (6 x 30m)
		{DayOfWeek: int(time.Tuesday), StartMinute: 9 * 60, EndMinute: 10 * 60}, // 09:00..10:00 (2 x 30m)
	})
	et := testEventType("deep-dive", "uid-deep", "host@example.com", "utc-sched", 30, 15, 15, 0)
	startDate := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	now := startDate.Add(-24 * time.Hour)

	existing := []scheduler.Booking{
		{
			ID:              "b1",
			EventTypeUID:    "uid-deep",
			EventTypeName:   "deep-dive",
			HostEmail:       "host@example.com",
			StartsAt:        time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC),
			EndsAt:          time.Date(2027, 1, 4, 10, 30, 0, 0, time.UTC),
			BufferBeforeMin: 15,
			BufferAfterMin:  15,
			Status:          scheduler.StatusConfirmed,
		},
		{
			ID:            "b-cancelled",
			EventTypeUID:  "uid-deep",
			EventTypeName: "deep-dive",
			HostEmail:     "host@example.com",
			StartsAt:      time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC),
			EndsAt:        time.Date(2027, 1, 4, 9, 30, 0, 0, time.UTC),
			Status:        scheduler.StatusCancelled,
		},
	}

	slots, err := scheduler.GenerateSlots(scheduler.SlotOptions{
		Schedule:      sched,
		EventType:     et,
		StartDate:     startDate,
		Days:          1,
		GuestTimezone: "UTC",
		Now:           now,
		Existing:      existing,
	})
	if err != nil {
		t.Fatal(err)
	}
	// b1 blocks 09:45..10:45; candidate has +-15m buffer:
	// 09:00-09:30 (eff 08:45..09:45) -> ALLOWED (touches 09:45!)
	// 09:30-10:00 (eff 09:15..10:15) -> BLOCKED
	// 10:00-10:30 -> BLOCKED
	// 10:30-11:00 -> BLOCKED
	// 11:00-11:30 (eff 10:45..11:45) -> ALLOWED (touches 10:45!)
	// 11:30-12:00 (eff 11:15..12:15) -> ALLOWED
	wantHours := []string{"09:00", "11:00", "11:30"}
	if len(slots) != len(wantHours) {
		t.Fatalf("got %d slots (%+v), want %v", len(slots), slots, wantHours)
	}
	for i, h := range wantHours {
		if got := slots[i].StartsAt.Format("15:04"); got != h {
			t.Fatalf("slot[%d] = %s, want %s", i, got, h)
		}
	}

	// Now enforce maxPerDay = 1: Monday already has 1 non-cancelled booking => 0 Monday slots, 2 Tuesday slots.
	et.Spec.MaxPerDay = 1
	capped, err := scheduler.GenerateSlots(scheduler.SlotOptions{
		Schedule:      sched,
		EventType:     et,
		StartDate:     startDate,
		Days:          2,
		GuestTimezone: "UTC",
		Now:           now,
		Existing:      existing,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(capped) != 2 {
		t.Fatalf("capped slots = %d (%+v), want 2 (Tuesday only)", len(capped), capped)
	}
	if capped[0].Date != "2027-01-05" {
		t.Fatalf("first capped slot date = %s, want 2027-01-05", capped[0].Date)
	}
}

func TestPostgresConcurrentDoubleBookingPrevention(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-conc")

	sched := testSchedule("utc", "host@example.com", "UTC", []schedulerv1alpha1.AvailabilityWindow{
		{DayOfWeek: int(time.Monday), StartMinute: 9 * 60, EndMinute: 17 * 60},
	})
	slotStart := time.Date(2027, 1, 4, 14, 0, 0, 0, time.UTC)
	slotEnd := slotStart.Add(30 * time.Minute)

	const callers = 12
	var wg sync.WaitGroup
	var succeeded, conflicts, otherErrs atomic.Int32
	start := make(chan struct{})

	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, err := scheduler.BookSlot(ctx, ws, scheduler.BookRequest{
				EventTypeUID:  "uid-conc",
				EventTypeName: "pair-session",
				HostEmail:     "host@example.com",
				GuestName:     fmt.Sprintf("Guest %d", idx),
				GuestEmail:    fmt.Sprintf("guest%d@example.com", idx),
				GuestTimezone: "UTC",
				StartsAt:      slotStart,
				EndsAt:        slotEnd,
				Schedule:      sched,
			})
			switch {
			case err == nil:
				succeeded.Add(1)
			case errors.Is(err, scheduler.ErrConflict):
				conflicts.Add(1)
			default:
				otherErrs.Add(1)
				t.Errorf("caller %d unexpected error: %v", idx, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if succeeded.Load() != 1 || conflicts.Load() != callers-1 || otherErrs.Load() != 0 {
		t.Fatalf("succeeded=%d conflicts=%d otherErrs=%d; want 1/%d/0",
			succeeded.Load(), conflicts.Load(), otherErrs.Load(), callers-1)
	}
}

func TestPostgresLifecycleBuffersMaxPerDayAndIsolation(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	sched := testSchedule("utc", "alice@example.com", "UTC", []schedulerv1alpha1.AvailabilityWindow{
		{DayOfWeek: int(time.Monday), StartMinute: 9 * 60, EndMinute: 17 * 60},
		{DayOfWeek: int(time.Tuesday), StartMinute: 9 * 60, EndMinute: 17 * 60},
	}, "2027-01-11")

	mon10 := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	b1, err := scheduler.BookSlot(ctx, wsA, scheduler.BookRequest{
		EventTypeUID:    "uid-a1",
		EventTypeName:   "arch-review",
		HostEmail:       "alice@example.com",
		GuestName:       "Bob",
		GuestEmail:      "bob@example.com",
		GuestTimezone:   "America/New_York",
		StartsAt:        mon10,
		EndsAt:          mon10.Add(30 * time.Minute),
		BufferBeforeMin: 15,
		BufferAfterMin:  15,
		MaxPerDay:       2,
		Notes:           "Bring diagrams",
		Schedule:        sched,
	})
	if err != nil {
		t.Fatalf("BookSlot b1 failed: %v", err)
	}

	// Booking inside buffer tail (10:30-11:00) must return ErrConflict.
	if _, err := scheduler.BookSlot(ctx, wsA, scheduler.BookRequest{
		EventTypeUID:  "uid-a1",
		EventTypeName: "arch-review",
		HostEmail:     "alice@example.com",
		GuestName:     "Carol",
		GuestEmail:    "carol@example.com",
		StartsAt:      mon10.Add(30 * time.Minute),
		EndsAt:        mon10.Add(60 * time.Minute),
		Schedule:      sched,
	}); !errors.Is(err, scheduler.ErrConflict) {
		t.Fatalf("buffer overlap err = %v, want ErrConflict", err)
	}

	// Second booking at 11:00-11:30 (outside buffer) succeeds.
	b2, err := scheduler.BookSlot(ctx, wsA, scheduler.BookRequest{
		EventTypeUID:  "uid-a1",
		EventTypeName: "arch-review",
		HostEmail:     "alice@example.com",
		GuestName:     "Carol",
		GuestEmail:    "carol@example.com",
		StartsAt:      mon10.Add(60 * time.Minute),
		EndsAt:        mon10.Add(90 * time.Minute),
		MaxPerDay:     2,
		Schedule:      sched,
	})
	if err != nil {
		t.Fatalf("BookSlot b2 failed: %v", err)
	}

	// Third booking on Monday violates maxPerDay = 2.
	if _, err := scheduler.BookSlot(ctx, wsA, scheduler.BookRequest{
		EventTypeUID:  "uid-a1",
		EventTypeName: "arch-review",
		HostEmail:     "alice@example.com",
		GuestName:     "Dan",
		GuestEmail:    "dan@example.com",
		StartsAt:      mon10.Add(3 * time.Hour),
		EndsAt:        mon10.Add(3*time.Hour + 30*time.Minute),
		MaxPerDay:     2,
		Schedule:      sched,
	}); !errors.Is(err, scheduler.ErrMaxPerDay) {
		t.Fatalf("maxPerDay err = %v, want ErrMaxPerDay", err)
	}

	// Blocked date is rejected.
	blockedDay := time.Date(2027, 1, 11, 10, 0, 0, 0, time.UTC)
	if _, err := scheduler.BookSlot(ctx, wsA, scheduler.BookRequest{
		EventTypeUID:  "uid-a1",
		EventTypeName: "arch-review",
		HostEmail:     "alice@example.com",
		GuestName:     "Eve",
		GuestEmail:    "eve@example.com",
		StartsAt:      blockedDay,
		EndsAt:        blockedDay.Add(30 * time.Minute),
		Schedule:      sched,
	}); !errors.Is(err, scheduler.ErrOutsideAvailability) {
		t.Fatalf("blocked date err = %v, want ErrOutsideAvailability", err)
	}

	// Workspace B can book the exact same host and time (cross-workspace isolation).
	bOther, err := scheduler.BookSlot(ctx, wsB, scheduler.BookRequest{
		EventTypeUID:  "uid-b1",
		EventTypeName: "arch-review",
		HostEmail:     "alice@example.com",
		GuestName:     "Mallory",
		GuestEmail:    "mallory@other.io",
		StartsAt:      mon10,
		EndsAt:        mon10.Add(30 * time.Minute),
		Schedule:      sched,
	})
	if err != nil {
		t.Fatalf("wsB BookSlot failed: %v", err)
	}

	// Reschedule b1 onto Tuesday 14:00 (conflict-free).
	tue14 := time.Date(2027, 1, 5, 14, 0, 0, 0, time.UTC)
	if _, err := scheduler.RescheduleBooking(ctx, wsA, scheduler.RescheduleRequest{
		BookingID: b1.ID,
		StartsAt:  mon10.Add(60 * time.Minute), // conflicts with b2
		EndsAt:    mon10.Add(90 * time.Minute),
		Schedule:  sched,
	}); !errors.Is(err, scheduler.ErrConflict) {
		t.Fatalf("conflicting reschedule err = %v, want ErrConflict", err)
	}
	resched, err := scheduler.RescheduleBooking(ctx, wsA, scheduler.RescheduleRequest{
		BookingID: b1.ID,
		StartsAt:  tue14,
		EndsAt:    tue14.Add(30 * time.Minute),
		Schedule:  sched,
	})
	if err != nil || resched.Status != scheduler.StatusRescheduled {
		t.Fatalf("RescheduleBooking = %+v, err = %v", resched, err)
	}

	// Cancel b2 and verify its Monday 11:00 slot is immediately freed.
	cancelled, err := scheduler.CancelBooking(ctx, wsA, b2.ID, "Schedule change")
	if err != nil || cancelled.Status != scheduler.StatusCancelled || cancelled.CancelReason != "Schedule change" {
		t.Fatalf("CancelBooking = %+v, err = %v", cancelled, err)
	}
	if _, err := scheduler.BookSlot(ctx, wsA, scheduler.BookRequest{
		EventTypeUID:  "uid-a1",
		EventTypeName: "arch-review",
		HostEmail:     "alice@example.com",
		GuestName:     "Frank",
		GuestEmail:    "frank@example.com",
		StartsAt:      mon10.Add(60 * time.Minute),
		EndsAt:        mon10.Add(90 * time.Minute),
		MaxPerDay:     2,
		Schedule:      sched,
	}); err != nil {
		t.Fatalf("re-booking freed slot after cancel failed: %v", err)
	}

	stats, err := scheduler.EventTypeStats(ctx, wsA, "uid-a1", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 3 || stats.Cancelled != 1 || stats.Upcoming != 2 {
		t.Fatalf("stats = %+v, want total=3 cancelled=1 upcoming=2", stats)
	}

	metrics, err := scheduler.ComputeWorkspaceMetrics(ctx, wsA, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || metrics.TotalBookings != 3 || metrics.CancelledCount != 1 {
		t.Fatalf("metrics = %+v, err = %v", metrics, err)
	}

	// Finalizer cleanup deletes wsA's rows for uid-a1 without touching wsB.
	if err := scheduler.DeleteEventTypeRows(ctx, wsA, "uid-a1"); err != nil {
		t.Fatal(err)
	}
	remainingA, err := scheduler.ListBookings(ctx, wsA, scheduler.BookingFilter{})
	if err != nil || len(remainingA) != 0 {
		t.Fatalf("wsA remaining = %d, err = %v; want 0", len(remainingA), err)
	}
	remainingB, err := scheduler.ListBookings(ctx, wsB, scheduler.BookingFilter{})
	if err != nil || len(remainingB) != 1 || remainingB[0].ID != bOther.ID {
		t.Fatalf("wsB remaining = %+v, err = %v; want 1 (%s)", remainingB, err, bOther.ID)
	}
}

func TestPostgresForcedRLSNonSuperuser(t *testing.T) {
	rawURL := strings.TrimSpace(os.Getenv("RAILGRID_TEST_POSTGRES_URL"))
	if rawURL == "" {
		t.Skip("RAILGRID_TEST_POSTGRES_URL not set")
	}
	ctx := t.Context()

	adminDB, err := sql.Open("postgres", rawURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = adminDB.Close() }()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	schema := "rls_sched_" + suffix
	role := "rls_user_" + suffix
	pass := "rls_pass_" + suffix

	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`CREATE SCHEMA %s`, schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminDB.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS %s CASCADE`, schema))
		_, _ = adminDB.Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, role))
	})
	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS`, role, pass)); err != nil {
		t.Fatal(err)
	}
	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`ALTER SCHEMA %s OWNER TO %s`, schema, role)); err != nil {
		t.Fatal(err)
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, pass)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	nonSuperURL := u.String()

	db, err := database.Open(ctx, database.Options{
		URL:        nonSuperURL,
		Migrations: migrations.Files(),
	})
	if err != nil {
		t.Fatalf("database.Open as non-superuser failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Seed a row in ws-one and a row in ws-two.
	now := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	if _, err := scheduler.BookSlot(ctx, db.Workspace("ws-one"), scheduler.BookRequest{
		ID:            "bk-one",
		EventTypeUID:  "uid-1",
		EventTypeName: "sync",
		HostEmail:     "host@example.com",
		GuestName:     "Alice",
		GuestEmail:    "alice@example.com",
		StartsAt:      now,
		EndsAt:        now.Add(30 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := scheduler.BookSlot(ctx, db.Workspace("ws-two"), scheduler.BookRequest{
		ID:            "bk-two",
		EventTypeUID:  "uid-2",
		EventTypeName: "sync",
		HostEmail:     "host@example.com",
		GuestName:     "Bob",
		GuestEmail:    "bob@example.com",
		StartsAt:      now,
		EndsAt:        now.Add(30 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	rawNonSuper, err := sql.Open("postgres", nonSuperURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rawNonSuper.Close() }()

	// 1. Verify relrowsecurity=true and relforcerowsecurity=true.
	var rls, forceRLS bool
	if err := rawNonSuper.QueryRowContext(ctx, `
		SELECT c.relrowsecurity, c.relforcerowsecurity
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relname = 'scheduler_bookings'`, schema).Scan(&rls, &forceRLS); err != nil {
		t.Fatal(err)
	}
	if !rls || !forceRLS {
		t.Fatalf("RLS flags = (rowsecurity=%v, forcerowsecurity=%v), want (true, true)", rls, forceRLS)
	}

	// 2. Verify policy has WITH CHECK clause.
	var polName, qual, withCheck string
	if err := rawNonSuper.QueryRowContext(ctx, `
		SELECT policyname, COALESCE(qual::text, ''), COALESCE(with_check::text, '')
		FROM pg_policies
		WHERE schemaname = $1 AND tablename = 'scheduler_bookings'`, schema).Scan(&polName, &qual, &withCheck); err != nil {
		t.Fatal(err)
	}
	if polName != "railgrid_workspace" || !strings.Contains(qual, "railgrid.workspace") || !strings.Contains(withCheck, "railgrid.workspace") {
		t.Fatalf("policy = (%q, qual=%q, with_check=%q), want railgrid_workspace with railgrid.workspace in USING and WITH CHECK", polName, qual, withCheck)
	}

	// 3. Unscoped SELECT returns 0 rows.
	var unscopedCount int
	if err := rawNonSuper.QueryRowContext(ctx, `SELECT COUNT(*) FROM scheduler_bookings`).Scan(&unscopedCount); err != nil {
		t.Fatal(err)
	}
	if unscopedCount != 0 {
		t.Fatalf("unscoped SELECT returned %d rows, want 0", unscopedCount)
	}

	// 4. Cross-workspace INSERT is rejected by WITH CHECK.
	tx, err := rawNonSuper.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-one', true)`); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	_, insertErr := tx.ExecContext(ctx, `
		INSERT INTO scheduler_bookings (workspace, id, event_type_uid, event_type_name, host_email, guest_name, guest_email, starts_at, ends_at)
		VALUES ('ws-two', 'bk-evil', 'uid-2', 'sync', 'host@example.com', 'Eve', 'eve@example.com', $1, $2)`,
		now.Add(time.Hour), now.Add(90*time.Minute))
	_ = tx.Rollback()
	if insertErr == nil {
		t.Fatal("expected cross-workspace INSERT to be rejected by RLS WITH CHECK")
	}

	// 5. Scoped SELECT sees only ws-one row.
	wsOneRows, err := scheduler.ListBookings(ctx, db.Workspace("ws-one"), scheduler.BookingFilter{})
	if err != nil || len(wsOneRows) != 1 || wsOneRows[0].ID != "bk-one" {
		t.Fatalf("ws-one rows = %+v, err = %v; want [bk-one]", wsOneRows, err)
	}
}

func TestComputeWeeklyUtilization(t *testing.T) {
	now := time.Date(2027, 1, 4, 8, 0, 0, 0, time.UTC) // Monday
	sched := testSchedule("core", "maya@acme.io", "UTC", []schedulerv1alpha1.AvailabilityWindow{
		{DayOfWeek: 1, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{DayOfWeek: 2, StartMinute: 9 * 60, EndMinute: 17 * 60},
	})
	ets := []schedulerv1alpha1.EventType{
		*testEventType("discovery", "u1", "maya@acme.io", "core", 30, 0, 0, 0),
		*testEventType("arch", "u2", "maya@acme.io", "core", 60, 0, 0, 0),
	}
	bookings := []scheduler.Booking{
		{EventTypeName: "discovery", StartsAt: now.Add(2 * time.Hour), EndsAt: now.Add(150 * time.Minute), Status: scheduler.StatusConfirmed},
		{EventTypeName: "arch", StartsAt: now.Add(4 * time.Hour), EndsAt: now.Add(5 * time.Hour), Status: scheduler.StatusConfirmed},
		{EventTypeName: "discovery", StartsAt: now.Add(26 * time.Hour), EndsAt: now.Add(26*time.Hour + 30*time.Minute), Status: scheduler.StatusCancelled},
	}
	util := scheduler.ComputeWeeklyUtilization(bookings, ets, []schedulerv1alpha1.AvailabilitySchedule{*sched}, now)
	if len(util.Daily) != 7 {
		t.Fatalf("expected 7 daily buckets, got %d", len(util.Daily))
	}
	if util.TotalBookings != 2 || util.TotalBookedMinutes != 90 {
		t.Fatalf("got total=%d mins=%d, want 2/90", util.TotalBookings, util.TotalBookedMinutes)
	}
	if util.Daily[0].Count != 2 || util.Daily[1].Cancelled != 1 {
		t.Fatalf("unexpected daily counts: %+v", util.Daily[:2])
	}
	if util.CancelRatePct < 33.0 || util.CancelRatePct > 34.0 {
		t.Fatalf("unexpected cancel rate: %.2f", util.CancelRatePct)
	}
	if util.FillRatePct <= 0 {
		t.Fatalf("expected positive fill rate, got %.2f", util.FillRatePct)
	}
	if len(util.TopEventTypes) != 2 || util.TopEventTypes[0].Name != "arch" {
		t.Fatalf("expected arch ranked first by booked minutes, got %+v", util.TopEventTypes)
	}
}

func TestGenerateSlots_DSTBoundaries(t *testing.T) {
	laLoc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}

	// Spring forward: Sunday 2027-03-14 (02:00 PST jumps to 03:00 PDT; 01:00 PST = 09:00 UTC, 03:00 PDT = 10:00 UTC).
	springSched := testSchedule("la-dst", "host@example.com", "America/Los_Angeles", []schedulerv1alpha1.AvailabilityWindow{
		{DayOfWeek: int(time.Sunday), StartMinute: 1 * 60, EndMinute: 4 * 60},
	})
	et := testEventType("dst-check", "uid-dst", "host@example.com", "la-dst", 60, 0, 0, 0)
	springStart := time.Date(2027, 3, 14, 0, 0, 0, 0, laLoc)
	springSlots, err := scheduler.GenerateSlots(scheduler.SlotOptions{
		Schedule:      springSched,
		EventType:     et,
		StartDate:     springStart,
		Days:          1,
		GuestTimezone: "UTC",
		Now:           springStart.Add(-24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("spring forward GenerateSlots failed: %v", err)
	}
	// Go's time.Date adds wall-clock duration across DST cleanly; verify UTC starts are strictly increasing and valid.
	if len(springSlots) < 2 {
		t.Fatalf("expected at least 2 slots across spring forward, got %+v", springSlots)
	}
	if !springSlots[0].StartsAt.Equal(time.Date(2027, 3, 14, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected first slot 09:00 UTC (01:00 PST), got %s", springSlots[0].StartsAt)
	}
	for i := 1; i < len(springSlots); i++ {
		if !springSlots[i].StartsAt.After(springSlots[i-1].StartsAt) {
			t.Fatalf("spring slots not strictly ascending: %+v", springSlots)
		}
	}

	// Fall back: Sunday 2027-11-07 (09:00 PDT/PST boundary check).
	fallSched := testSchedule("la-fall", "host@example.com", "America/Los_Angeles", []schedulerv1alpha1.AvailabilityWindow{
		{DayOfWeek: int(time.Sunday), StartMinute: 9 * 60, EndMinute: 11 * 60},
	})
	fallStart := time.Date(2027, 11, 7, 0, 0, 0, 0, laLoc)
	fallSlots, err := scheduler.GenerateSlots(scheduler.SlotOptions{
		Schedule:      fallSched,
		EventType:     et,
		StartDate:     fallStart,
		Days:          1,
		GuestTimezone: "America/Los_Angeles",
		Now:           fallStart.Add(-24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("fall back GenerateSlots failed: %v", err)
	}
	// 09:00 PST on 2027-11-07 is 17:00 UTC (UTC-8), not 16:00 UTC (PDT).
	if len(fallSlots) != 2 {
		t.Fatalf("expected 2 fall-back slots, got %+v", fallSlots)
	}
	wantFallUTC := time.Date(2027, 11, 7, 17, 0, 0, 0, time.UTC)
	if !fallSlots[0].StartsAt.Equal(wantFallUTC) {
		t.Fatalf("fall-back first slot UTC = %s, want %s (PST)", fallSlots[0].StartsAt, wantFallUTC)
	}
	if !strings.Contains(fallSlots[0].DisplayStart, "09:00 PST") {
		t.Fatalf("expected 09:00 PST display label, got %q", fallSlots[0].DisplayStart)
	}
}
