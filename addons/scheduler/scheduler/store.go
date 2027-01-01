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

package scheduler

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	schedulerv1alpha1 "github.com/railgrid/addon-samples/addons/scheduler/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

const (
	StatusConfirmed   = "confirmed"
	StatusRescheduled = "rescheduled"
	StatusCancelled   = "cancelled"
)

var (
	// ErrConflict indicates the requested interval (including buffers) overlaps
	// an existing non-cancelled booking for the same host.
	ErrConflict = errors.New("slot conflicts with an existing booking")
	// ErrMaxPerDay indicates the event type reached its maxPerDay booking cap.
	ErrMaxPerDay = errors.New("daily booking limit reached for this event type")
	// ErrOutsideAvailability indicates the requested interval falls outside the
	// host's schedule windows or on a blocked date.
	ErrOutsideAvailability = errors.New("requested time is outside the host's availability")
	// ErrNotFound indicates the booking ID does not exist in this workspace.
	ErrNotFound = errors.New("booking not found")
	// ErrInactive indicates the event type is paused.
	ErrInactive = errors.New("event type is paused")
	// ErrInvalidInput indicates malformed booking parameters.
	ErrInvalidInput = errors.New("invalid booking input")
)

// Booking represents one row in scheduler_bookings.
type Booking struct {
	ID              string    `json:"id"`
	EventTypeUID    string    `json:"eventTypeUid"`
	EventTypeName   string    `json:"eventTypeName"`
	HostEmail       string    `json:"hostEmail"`
	GuestName       string    `json:"guestName"`
	GuestEmail      string    `json:"guestEmail"`
	GuestTimezone   string    `json:"guestTimezone"`
	StartsAt        time.Time `json:"startsAt"`
	EndsAt          time.Time `json:"endsAt"`
	BufferBeforeMin int       `json:"bufferBeforeMin"`
	BufferAfterMin  int       `json:"bufferAfterMin"`
	Status          string    `json:"status"`
	Notes           string    `json:"notes,omitempty"`
	CancelReason    string    `json:"cancelReason,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// BookingStats aggregates booking counters for an EventType.
type BookingStats struct {
	Upcoming  int `json:"upcoming"`
	Total     int `json:"total"`
	Cancelled int `json:"cancelled"`
}

// WorkspaceMetrics aggregates workspace-wide booking KPIs.
type WorkspaceMetrics struct {
	UpcomingBookings int     `json:"upcomingBookings"`
	BookingsLast7d   int     `json:"bookingsLast7d"`
	TotalBookings    int     `json:"totalBookings"`
	CancelledCount   int     `json:"cancelledCount"`
	CancellationRate float64 `json:"cancellationRate"`
}

// DailyUtilization captures booking count and duration for one UTC calendar day.
type DailyUtilization struct {
	Date          string `json:"date"`
	Label         string `json:"label"`
	Count         int    `json:"count"`
	Cancelled     int    `json:"cancelled"`
	BookedMinutes int    `json:"bookedMinutes"`
}

// EventTypeUtilization ranks an event type by booked volume.
type EventTypeUtilization struct {
	Name          string  `json:"name"`
	Title         string  `json:"title"`
	ColorToken    string  `json:"colorToken"`
	Bookings      int     `json:"bookings"`
	Upcoming      int     `json:"upcoming"`
	BookedMinutes int     `json:"bookedMinutes"`
	SharePct      float64 `json:"sharePct"`
}

// WeeklyUtilization aggregates 7-day booking throughput, fill rate, and top event types.
type WeeklyUtilization struct {
	Daily                 []DailyUtilization     `json:"daily"`
	TotalBookings         int                    `json:"totalBookings"`
	TotalBookedMinutes    int                    `json:"totalBookedMinutes"`
	WeeklyCapacityMinutes int                    `json:"weeklyCapacityMinutes"`
	FillRatePct           float64                `json:"fillRatePct"`
	CancelRatePct         float64                `json:"cancelRatePct"`
	TopEventTypes         []EventTypeUtilization `json:"topEventTypes"`
}

// BookingFilter constrains ListBookings.
type BookingFilter struct {
	EventTypeName string
	EventTypeUID  string
	HostEmail     string
	Status        string
	From          time.Time
	To            time.Time
	Limit         int
}

// BookRequest defines inputs for BookSlot.
type BookRequest struct {
	ID              string
	EventTypeUID    string
	EventTypeName   string
	HostEmail       string
	GuestName       string
	GuestEmail      string
	GuestTimezone   string
	StartsAt        time.Time
	EndsAt          time.Time
	BufferBeforeMin int
	BufferAfterMin  int
	MaxPerDay       int
	Notes           string
	Schedule        *schedulerv1alpha1.AvailabilitySchedule
	// SkipAvailabilityCheck skips window containment validation (used for seeding past/custom demos if needed).
	SkipAvailabilityCheck bool
}

// RescheduleRequest defines inputs for RescheduleBooking.
type RescheduleRequest struct {
	BookingID             string
	StartsAt              time.Time
	EndsAt                time.Time
	GuestTimezone         string
	Notes                 *string
	MaxPerDay             int
	Schedule              *schedulerv1alpha1.AvailabilitySchedule
	SkipAvailabilityCheck bool
}

func newBookingID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "bk_" + hex.EncodeToString(b[:]), nil
}

func normalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func lockHost(ctx context.Context, tx *database.Tx, hostEmail string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, normalizeEmail(hostEmail))
	return err
}

func scanBooking(row interface {
	Scan(dest ...any) error
}) (Booking, error) {
	var b Booking
	err := row.Scan(
		&b.ID,
		&b.EventTypeUID,
		&b.EventTypeName,
		&b.HostEmail,
		&b.GuestName,
		&b.GuestEmail,
		&b.GuestTimezone,
		&b.StartsAt,
		&b.EndsAt,
		&b.BufferBeforeMin,
		&b.BufferAfterMin,
		&b.Status,
		&b.Notes,
		&b.CancelReason,
		&b.CreatedAt,
		&b.UpdatedAt,
	)
	if err != nil {
		return Booking{}, err
	}
	b.StartsAt = b.StartsAt.UTC()
	b.EndsAt = b.EndsAt.UTC()
	b.CreatedAt = b.CreatedAt.UTC()
	b.UpdatedAt = b.UpdatedAt.UTC()
	return b, nil
}

const bookingColumns = `id, event_type_uid, event_type_name, host_email, guest_name, guest_email, guest_timezone, starts_at, ends_at, buffer_before_min, buffer_after_min, status, notes, cancel_reason, created_at, updated_at`

func checkConflictsAndLimit(
	ctx context.Context,
	tx *database.Tx,
	hostEmail string,
	eventTypeUID string,
	startsAt, endsAt time.Time,
	bufBeforeMin, bufAfterMin int,
	maxPerDay int,
	sched *schedulerv1alpha1.AvailabilitySchedule,
	excludeBookingID string,
) error {
	normHost := normalizeEmail(hostEmail)
	candEffStart := startsAt.UTC().Add(-time.Duration(max(0, bufBeforeMin)) * time.Minute)
	candEffEnd := endsAt.UTC().Add(time.Duration(max(0, bufAfterMin)) * time.Minute)

	// Query a padded window to catch any booking whose buffers could touch ours
	// as well as same-day bookings for maxPerDay enforcement.
	windowStart := startsAt.UTC().Add(-24 * time.Hour)
	windowEnd := endsAt.UTC().Add(24 * time.Hour)

	rows, err := tx.Query(ctx, `SELECT id, event_type_uid, starts_at, ends_at, buffer_before_min, buffer_after_min
		FROM scheduler_bookings
		WHERE workspace = $1
		  AND lower(host_email) = $2
		  AND status <> 'cancelled'
		  AND ends_at >= $3
		  AND starts_at <= $4`, normHost, windowStart, windowEnd)
	if err != nil {
		return err
	}
	type existingRow struct {
		id           string
		eventTypeUID string
		startsAt     time.Time
		endsAt       time.Time
		bufBefore    int
		bufAfter     int
	}
	var existing []existingRow
	for rows.Next() {
		var er existingRow
		if err := rows.Scan(&er.id, &er.eventTypeUID, &er.startsAt, &er.endsAt, &er.bufBefore, &er.bufAfter); err != nil {
			_ = rows.Close()
			return err
		}
		existing = append(existing, er)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}

	hostLoc := time.UTC
	if sched != nil {
		if loc, _, err := LoadTimezone(sched.Spec.Timezone); err == nil {
			hostLoc = loc
		}
	}
	targetDate := hostDateKey(startsAt, hostLoc)
	dayCount := 0

	for _, er := range existing {
		if excludeBookingID != "" && er.id == excludeBookingID {
			continue
		}
		existEffStart := er.startsAt.UTC().Add(-time.Duration(max(0, er.bufBefore)) * time.Minute)
		existEffEnd := er.endsAt.UTC().Add(time.Duration(max(0, er.bufAfter)) * time.Minute)
		if IntervalOverlaps(candEffStart, candEffEnd, existEffStart, existEffEnd) {
			return fmt.Errorf("%w (existing booking %s)", ErrConflict, er.id)
		}
		if maxPerDay > 0 && er.eventTypeUID == eventTypeUID && hostDateKey(er.startsAt, hostLoc) == targetDate {
			dayCount++
		}
	}
	if maxPerDay > 0 && dayCount >= maxPerDay {
		return fmt.Errorf("%w (%d/%d on %s)", ErrMaxPerDay, dayCount, maxPerDay, targetDate)
	}
	return nil
}

// BookSlot transactionally books a slot for a host using a per-(workspace, host_email)
// Postgres advisory transaction lock so concurrent requests can never double-book.
func BookSlot(ctx context.Context, ws database.Workspace, req BookRequest) (Booking, error) {
	req.HostEmail = normalizeEmail(req.HostEmail)
	req.GuestEmail = strings.TrimSpace(req.GuestEmail)
	req.GuestName = strings.TrimSpace(req.GuestName)
	if req.EventTypeUID == "" || req.EventTypeName == "" {
		return Booking{}, fmt.Errorf("%w: eventTypeUid and eventTypeName are required", ErrInvalidInput)
	}
	if req.HostEmail == "" || req.GuestName == "" || req.GuestEmail == "" {
		return Booking{}, fmt.Errorf("%w: hostEmail, guestName, and guestEmail are required", ErrInvalidInput)
	}
	if !req.EndsAt.After(req.StartsAt) {
		return Booking{}, fmt.Errorf("%w: endsAt must be after startsAt", ErrInvalidInput)
	}
	if req.BufferBeforeMin < 0 || req.BufferAfterMin < 0 {
		return Booking{}, fmt.Errorf("%w: buffers cannot be negative", ErrInvalidInput)
	}
	_, guestTZ, err := LoadTimezone(req.GuestTimezone)
	if err != nil {
		return Booking{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	if !req.SkipAvailabilityCheck && req.Schedule != nil {
		ok, err := isWithinSchedule(req.Schedule, req.StartsAt, req.EndsAt)
		if err != nil {
			return Booking{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		if !ok {
			return Booking{}, ErrOutsideAvailability
		}
	}

	id := strings.TrimSpace(req.ID)
	if id == "" {
		id, err = newBookingID()
		if err != nil {
			return Booking{}, err
		}
	}

	var created Booking
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		if err := lockHost(ctx, tx, req.HostEmail); err != nil {
			return err
		}
		if err := checkConflictsAndLimit(
			ctx, tx,
			req.HostEmail, req.EventTypeUID,
			req.StartsAt, req.EndsAt,
			req.BufferBeforeMin, req.BufferAfterMin,
			req.MaxPerDay, req.Schedule, "",
		); err != nil {
			return err
		}
		row := tx.QueryRow(ctx, `INSERT INTO scheduler_bookings (
			workspace, id, event_type_uid, event_type_name, host_email,
			guest_name, guest_email, guest_timezone,
			starts_at, ends_at, buffer_before_min, buffer_after_min,
			status, notes
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 'confirmed', $13)
		RETURNING `+bookingColumns,
			id, req.EventTypeUID, req.EventTypeName, req.HostEmail,
			req.GuestName, req.GuestEmail, guestTZ,
			req.StartsAt.UTC(), req.EndsAt.UTC(), req.BufferBeforeMin, req.BufferAfterMin,
			strings.TrimSpace(req.Notes),
		)
		var scanErr error
		created, scanErr = scanBooking(row)
		return scanErr
	})
	if err != nil {
		return Booking{}, err
	}
	return created, nil
}

// RescheduleBooking transactionally moves an existing booking to a new
// conflict-free slot under the host advisory lock.
func RescheduleBooking(ctx context.Context, ws database.Workspace, req RescheduleRequest) (Booking, error) {
	if strings.TrimSpace(req.BookingID) == "" {
		return Booking{}, fmt.Errorf("%w: bookingId is required", ErrInvalidInput)
	}
	if !req.EndsAt.After(req.StartsAt) {
		return Booking{}, fmt.Errorf("%w: endsAt must be after startsAt", ErrInvalidInput)
	}
	guestTZ := ""
	if strings.TrimSpace(req.GuestTimezone) != "" {
		_, tz, err := LoadTimezone(req.GuestTimezone)
		if err != nil {
			return Booking{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		guestTZ = tz
	}
	if !req.SkipAvailabilityCheck && req.Schedule != nil {
		ok, err := isWithinSchedule(req.Schedule, req.StartsAt, req.EndsAt)
		if err != nil {
			return Booking{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		if !ok {
			return Booking{}, ErrOutsideAvailability
		}
	}

	var updated Booking
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		cur, err := scanBooking(tx.QueryRow(ctx, `SELECT `+bookingColumns+` FROM scheduler_bookings WHERE workspace = $1 AND id = $2`, req.BookingID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if cur.Status == StatusCancelled {
			return fmt.Errorf("%w: cannot reschedule a cancelled booking", ErrInvalidInput)
		}
		if err := lockHost(ctx, tx, cur.HostEmail); err != nil {
			return err
		}
		if err := checkConflictsAndLimit(
			ctx, tx,
			cur.HostEmail, cur.EventTypeUID,
			req.StartsAt, req.EndsAt,
			cur.BufferBeforeMin, cur.BufferAfterMin,
			req.MaxPerDay, req.Schedule, cur.ID,
		); err != nil {
			return err
		}
		nextTZ := cur.GuestTimezone
		if guestTZ != "" {
			nextTZ = guestTZ
		}
		nextNotes := cur.Notes
		if req.Notes != nil {
			nextNotes = strings.TrimSpace(*req.Notes)
		}
		row := tx.QueryRow(ctx, `UPDATE scheduler_bookings
			SET starts_at = $3,
			    ends_at = $4,
			    guest_timezone = $5,
			    notes = $6,
			    status = 'rescheduled',
			    updated_at = now()
			WHERE workspace = $1 AND id = $2
			RETURNING `+bookingColumns,
			cur.ID, req.StartsAt.UTC(), req.EndsAt.UTC(), nextTZ, nextNotes,
		)
		updated, err = scanBooking(row)
		return err
	})
	if err != nil {
		return Booking{}, err
	}
	return updated, nil
}

// CancelBooking marks a booking cancelled so its slot is freed immediately.
func CancelBooking(ctx context.Context, ws database.Workspace, bookingID, reason string) (Booking, error) {
	if strings.TrimSpace(bookingID) == "" {
		return Booking{}, fmt.Errorf("%w: bookingId is required", ErrInvalidInput)
	}
	row := ws.QueryRow(ctx, `UPDATE scheduler_bookings
		SET status = 'cancelled',
		    cancel_reason = $3,
		    updated_at = now()
		WHERE workspace = $1 AND id = $2
		RETURNING `+bookingColumns,
		strings.TrimSpace(bookingID), strings.TrimSpace(reason),
	)
	b, err := scanBooking(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Booking{}, ErrNotFound
		}
		return Booking{}, err
	}
	return b, nil
}

// GetBooking retrieves one booking by ID within the workspace.
func GetBooking(ctx context.Context, ws database.Workspace, id string) (Booking, error) {
	row := ws.QueryRow(ctx, `SELECT `+bookingColumns+` FROM scheduler_bookings WHERE workspace = $1 AND id = $2`, strings.TrimSpace(id))
	b, err := scanBooking(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Booking{}, ErrNotFound
		}
		return Booking{}, err
	}
	return b, nil
}

// ListBookings lists bookings matching filter, earliest starts_at first.
func ListBookings(ctx context.Context, ws database.Workspace, f BookingFilter) ([]Booking, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var fromPtr, toPtr any
	if !f.From.IsZero() {
		fromPtr = f.From.UTC()
	}
	if !f.To.IsZero() {
		toPtr = f.To.UTC()
	}
	rows, err := ws.Query(ctx, `SELECT `+bookingColumns+`
		FROM scheduler_bookings
		WHERE workspace = $1
		  AND ($2 = '' OR event_type_name = $2)
		  AND ($3 = '' OR event_type_uid = $3)
		  AND ($4 = '' OR lower(host_email) = lower($4))
		  AND ($5 = '' OR status = $5)
		  AND ($6::timestamptz IS NULL OR ends_at >= $6::timestamptz)
		  AND ($7::timestamptz IS NULL OR starts_at <= $7::timestamptz)
		ORDER BY starts_at ASC, id ASC
		LIMIT $8`,
		strings.TrimSpace(f.EventTypeName),
		strings.TrimSpace(f.EventTypeUID),
		strings.TrimSpace(f.HostEmail),
		strings.TrimSpace(f.Status),
		fromPtr,
		toPtr,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Booking{}
	for rows.Next() {
		b, err := scanBooking(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// EventTypeStats computes upcoming, total, and cancelled counts for one EventType UID.
func EventTypeStats(ctx context.Context, ws database.Workspace, eventTypeUID string, now time.Time) (BookingStats, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var s BookingStats
	err := ws.QueryRow(ctx, `SELECT
		COUNT(*) FILTER (WHERE status <> 'cancelled' AND ends_at > $3),
		COUNT(*),
		COUNT(*) FILTER (WHERE status = 'cancelled')
		FROM scheduler_bookings
		WHERE workspace = $1 AND event_type_uid = $2`,
		eventTypeUID, now.UTC(),
	).Scan(&s.Upcoming, &s.Total, &s.Cancelled)
	return s, err
}

// ComputeWorkspaceMetrics computes KPI metrics across all bookings in the workspace.
func ComputeWorkspaceMetrics(ctx context.Context, ws database.Workspace, now time.Time) (WorkspaceMetrics, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var m WorkspaceMetrics
	since7d := now.UTC().Add(-7 * 24 * time.Hour)
	err := ws.QueryRow(ctx, `SELECT
		COUNT(*) FILTER (WHERE status <> 'cancelled' AND ends_at > $2),
		COUNT(*) FILTER (WHERE created_at >= $3),
		COUNT(*),
		COUNT(*) FILTER (WHERE status = 'cancelled')
		FROM scheduler_bookings
		WHERE workspace = $1`,
		now.UTC(), since7d,
	).Scan(&m.UpcomingBookings, &m.BookingsLast7d, &m.TotalBookings, &m.CancelledCount)
	if err != nil {
		return m, err
	}
	if m.TotalBookings > 0 {
		m.CancellationRate = float64(m.CancelledCount) * 100.0 / float64(m.TotalBookings)
	}
	return m, nil
}

// ComputeWeeklyUtilization calculates a 7-day rolling booking utilization view
// starting at the UTC day of now (plus any bookings within the upcoming 7 days),
// falling back to all non-cancelled activity counts when computing top event types.
func ComputeWeeklyUtilization(
	bookings []Booking,
	eventTypes []schedulerv1alpha1.EventType,
	schedules []schedulerv1alpha1.AvailabilitySchedule,
	now time.Time,
) WeeklyUtilization {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)

	daily := make([]DailyUtilization, 7)
	dayIdx := make(map[string]int, 7)
	for i := 0; i < 7; i++ {
		d := today.AddDate(0, 0, i)
		key := d.Format("2006-01-02")
		daily[i] = DailyUtilization{
			Date:  key,
			Label: d.Format("Mon"),
		}
		dayIdx[key] = i
	}

	var weeklyCapMin int
	seenHost := map[string]struct{}{}
	for i := range schedules {
		host := normalizeEmail(schedules[i].Spec.HostEmail)
		if host != "" {
			if _, ok := seenHost[host]; ok {
				continue
			}
			seenHost[host] = struct{}{}
		}
		weeklyCapMin += int(WeeklyMinutes(&schedules[i]))
	}

	etMeta := make(map[string]schedulerv1alpha1.EventType, len(eventTypes))
	for i := range eventTypes {
		etMeta[eventTypes[i].Name] = eventTypes[i]
	}

	type agg struct {
		bookings int
		upcoming int
		minutes  int
	}
	byET := map[string]*agg{}
	totalWindowBookings := 0
	totalWindowCancelled := 0
	totalBookedMin := 0
	totalAllActive := 0

	for _, b := range bookings {
		durMin := int(b.EndsAt.Sub(b.StartsAt).Minutes())
		if durMin < 0 {
			durMin = 0
		}
		a := byET[b.EventTypeName]
		if a == nil {
			a = &agg{}
			byET[b.EventTypeName] = a
		}
		a.bookings++
		if b.Status != StatusCancelled {
			totalAllActive++
			a.minutes += durMin
			if b.EndsAt.After(now) {
				a.upcoming++
			}
		}

		key := b.StartsAt.UTC().Format("2006-01-02")
		if idx, ok := dayIdx[key]; ok {
			totalWindowBookings++
			if b.Status == StatusCancelled {
				daily[idx].Cancelled++
				totalWindowCancelled++
			} else {
				daily[idx].Count++
				daily[idx].BookedMinutes += durMin
				totalBookedMin += durMin
			}
		}
	}

	// If no bookings fall in the next 7 UTC days, report overall cancellation ratio cleanly.
	cancelRate := 0.0
	if totalWindowBookings > 0 {
		cancelRate = float64(totalWindowCancelled) * 100.0 / float64(totalWindowBookings)
	} else if len(bookings) > 0 {
		cancelled := 0
		for _, b := range bookings {
			if b.Status == StatusCancelled {
				cancelled++
			}
		}
		cancelRate = float64(cancelled) * 100.0 / float64(len(bookings))
	}

	fillRate := 0.0
	if weeklyCapMin > 0 {
		fillRate = float64(totalBookedMin) * 100.0 / float64(weeklyCapMin)
		if fillRate > 100 {
			fillRate = 100
		}
	}

	top := make([]EventTypeUtilization, 0, len(byET))
	for name, a := range byET {
		title := name
		color := "accent"
		if et, ok := etMeta[name]; ok {
			if et.Spec.Title != "" {
				title = et.Spec.Title
			}
			if et.Spec.ColorToken != "" {
				color = et.Spec.ColorToken
			}
		}
		share := 0.0
		if totalAllActive > 0 {
			activeForET := a.bookings
			if len(bookings) > 0 {
				cancelledForET := 0
				for _, b := range bookings {
					if b.EventTypeName == name && b.Status == StatusCancelled {
						cancelledForET++
					}
				}
				activeForET = a.bookings - cancelledForET
			}
			share = float64(activeForET) * 100.0 / float64(totalAllActive)
		}
		top = append(top, EventTypeUtilization{
			Name:          name,
			Title:         title,
			ColorToken:    color,
			Bookings:      a.bookings,
			Upcoming:      a.upcoming,
			BookedMinutes: a.minutes,
			SharePct:      share,
		})
	}
	// Deterministic ordering by booked minutes desc, then bookings desc, then name.
	for i := 0; i < len(top); i++ {
		for j := i + 1; j < len(top); j++ {
			swap := false
			if top[j].BookedMinutes != top[i].BookedMinutes {
				swap = top[j].BookedMinutes > top[i].BookedMinutes
			} else if top[j].Bookings != top[i].Bookings {
				swap = top[j].Bookings > top[i].Bookings
			} else {
				swap = top[j].Title < top[i].Title
			}
			if swap {
				top[i], top[j] = top[j], top[i]
			}
		}
	}
	if len(top) > 5 {
		top = top[:5]
	}

	return WeeklyUtilization{
		Daily:                 daily,
		TotalBookings:         totalWindowBookings - totalWindowCancelled,
		TotalBookedMinutes:    totalBookedMin,
		WeeklyCapacityMinutes: weeklyCapMin,
		FillRatePct:           fillRate,
		CancelRatePct:         cancelRate,
		TopEventTypes:         top,
	}
}

// DeleteEventTypeRows deletes every booking belonging to eventTypeUID inside
// the workspace. Called by the EventType finalizer before releasing the object.
func DeleteEventTypeRows(ctx context.Context, ws database.Workspace, eventTypeUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM scheduler_bookings WHERE workspace = $1 AND event_type_uid = $2`, eventTypeUID)
	return err
}
