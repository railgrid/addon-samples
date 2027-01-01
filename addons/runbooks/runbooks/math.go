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

// Package runbooks holds the runbooks add-on's domain logic: exact integer
// metrics, step transition guards, CSV export, analytics aggregation, and
// workspace-scoped Postgres statements on runbook_step_runs.
package runbooks

import (
	"fmt"
	"time"
)

// SuccessRateBps computes succeeded * 10000 / terminal using exact integer
// arithmetic. Returns 0 when terminal <= 0 and clamps to [0, 10000].
func SuccessRateBps(succeeded, terminal int64) int64 {
	if terminal <= 0 || succeeded <= 0 {
		return 0
	}
	if succeeded >= terminal {
		return 10000
	}
	return succeeded * 10000 / terminal
}

// ProgressBps computes done * 10000 / total using exact integer arithmetic.
// Returns 0 when total <= 0 and clamps to [0, 10000].
func ProgressBps(done, total int64) int64 {
	if total <= 0 || done <= 0 {
		return 0
	}
	if done >= total {
		return 10000
	}
	return done * 10000 / total
}

// AvgDurationSeconds returns totalSeconds / count using integer division.
// Returns 0 when count <= 0 or totalSeconds <= 0.
func AvgDurationSeconds(totalSeconds, count int64) int64 {
	if count <= 0 || totalSeconds <= 0 {
		return 0
	}
	return totalSeconds / count
}

// DurationMinutes converts whole seconds to rounded-nearest integer minutes.
// Non-zero durations below 30 seconds return 0 unless rounded up explicitly;
// exact formula: (seconds + 30) / 60 for positive durations.
func DurationMinutes(seconds int64) int32 {
	if seconds <= 0 {
		return 0
	}
	return int32((seconds + 30) / 60)
}

// AvgDurationMinutes computes the integer average duration in minutes across
// count executions totaling totalSeconds.
func AvgDurationMinutes(totalSeconds, count int64) int32 {
	return DurationMinutes(AvgDurationSeconds(totalSeconds, count))
}

// SLAVarianceSeconds returns actualSeconds - estimatedMinutes*60.
// Negative means faster than SLA; positive means over estimate.
func SLAVarianceSeconds(actualSeconds int64, estimatedMinutes int32) int64 {
	if estimatedMinutes <= 0 {
		return 0
	}
	return actualSeconds - int64(estimatedMinutes)*60
}

// SLAVarianceBps returns (actualSeconds - estimatedSeconds) * 10000 / estimatedSeconds.
// Returns 0 when estimatedMinutes <= 0.
func SLAVarianceBps(actualSeconds int64, estimatedMinutes int32) int64 {
	if estimatedMinutes <= 0 {
		return 0
	}
	estimatedSeconds := int64(estimatedMinutes) * 60
	return (actualSeconds - estimatedSeconds) * 10000 / estimatedSeconds
}

// StepDurationSeconds computes non-negative whole seconds between startedAt and finishedAt.
func StepDurationSeconds(startedAt, finishedAt *time.Time) int64 {
	if startedAt == nil || finishedAt == nil {
		return 0
	}
	diff := int64(finishedAt.Sub(*startedAt) / time.Second)
	if diff < 0 {
		return 0
	}
	return diff
}

// ElapsedSeconds computes whole non-negative seconds from startedAt until
// finishedAt (or now if still running).
func ElapsedSeconds(startedAt, finishedAt *time.Time, now time.Time) int64 {
	if startedAt == nil {
		return 0
	}
	end := now
	if finishedAt != nil {
		end = *finishedAt
	}
	diff := int64(end.Sub(*startedAt) / time.Second)
	if diff < 0 {
		return 0
	}
	return diff
}

// FormatBpsPercent formats basis points (e.g. 9250) as "92.5%" using integer math only.
func FormatBpsPercent(bps int64) string {
	neg := bps < 0
	if neg {
		bps = -bps
	}
	whole := bps / 100
	tenth := (bps % 100) / 10
	prefix := ""
	if neg {
		prefix = "-"
	}
	if tenth == 0 {
		return fmt.Sprintf("%s%d%%", prefix, whole)
	}
	return fmt.Sprintf("%s%d.%d%%", prefix, whole, tenth)
}
