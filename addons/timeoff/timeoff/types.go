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

// Package timeoff holds the domain math, validation, CSV export, and Postgres
// operations for addon-timeoff. Every SQL statement runs through a
// database.Workspace so $1 is always the tenant workspace and row-level
// security enforces isolation.
package timeoff

import (
	"errors"
	"time"
)

// Leave request statuses.
const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusDenied    = "denied"
	StatusCancelled = "cancelled"
)

// Leave ledger kinds.
const (
	LedgerAccrual    = "accrual"
	LedgerUsage      = "usage"
	LedgerRefund     = "refund"
	LedgerAdjustment = "adjustment"
	LedgerCarryover  = "carryover"
)

// Standard hours per working day.
const HoursPerWorkingDay int32 = 8

// Domain sentinel errors mapped to HTTP status codes by backend.go.
var (
	ErrInvalidInput        = errors.New("invalid input")
	ErrInvalidDates        = errors.New("invalid date range")
	ErrMinNotice           = errors.New("insufficient notice days")
	ErrOverlap             = errors.New("overlapping leave request")
	ErrInsufficientBalance = errors.New("insufficient leave balance")
	ErrNotFound            = errors.New("record not found")
	ErrInvalidTransition   = errors.New("invalid leave request status transition")
	ErrPolicyInactive      = errors.New("leave policy is inactive")
)

// LeaveRequest represents one row of leave_requests.
type LeaveRequest struct {
	ID            string     `json:"id"`
	EmployeeUID   string     `json:"employeeUid"`
	EmployeeName  string     `json:"employeeName"`
	EmployeeEmail string     `json:"employeeEmail"`
	Department    string     `json:"department"`
	PolicyName    string     `json:"policyName"`
	LeaveType     string     `json:"leaveType"`
	StartDate     string     `json:"startDate"`
	EndDate       string     `json:"endDate"`
	Hours         int32      `json:"hours"`
	Status        string     `json:"status"`
	Reason        string     `json:"reason"`
	DecisionNote  string     `json:"decisionNote"`
	DecidedBy     string     `json:"decidedBy"`
	DecidedAt     *time.Time `json:"decidedAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
}

// LedgerEntry represents one immutable row of leave_ledger.
type LedgerEntry struct {
	ID           string    `json:"id"`
	EmployeeUID  string    `json:"employeeUid"`
	EmployeeName string    `json:"employeeName"`
	RequestID    *string   `json:"requestId,omitempty"`
	Kind         string    `json:"kind"`
	DeltaHours   int32     `json:"deltaHours"`
	Note         string    `json:"note"`
	RecordedBy   string    `json:"recordedBy"`
	CreatedAt    time.Time `json:"createdAt"`
}

// EmployeeTotals holds aggregated integer-hour totals derived from Postgres.
type EmployeeTotals struct {
	UsedHours            int32 `json:"usedHours"`
	PendingHours         int32 `json:"pendingHours"`
	AdjustedHours        int32 `json:"adjustedHours"`
	PendingRequestCount  int32 `json:"pendingRequestCount"`
	UpcomingRequestCount int32 `json:"upcomingRequestCount"`
}

// PolicyTotals holds aggregated integer-hour totals for a LeavePolicy.
type PolicyTotals struct {
	PendingCount     int32 `json:"pendingCount"`
	ApprovedHoursYTD int32 `json:"approvedHoursYTD"`
}

// BalanceSummary is the full exact-integer balance breakdown for an employee.
type BalanceSummary struct {
	StartingHours        int32 `json:"startingHours"`
	AccruedHours         int32 `json:"accruedHours"`
	AdjustedHours        int32 `json:"adjustedHours"`
	UsedHours            int32 `json:"usedHours"`
	PendingHours         int32 `json:"pendingHours"`
	AvailableHours       int32 `json:"availableHours"`
	PendingRequestCount  int32 `json:"pendingRequestCount"`
	UpcomingRequestCount int32 `json:"upcomingRequestCount"`
}

// PolicyParams holds policy rules used during request validation.
type PolicyParams struct {
	Name             string
	LeaveType        string
	MaxNegativeHours int32
	RequiresApproval bool
	MinNoticeDays    int32
	Holidays         []string
	Active           bool
}

// EmployeeParams holds employee metadata and opening hours.
type EmployeeParams struct {
	ObjectName    string
	UID           string
	EmployeeName  string
	EmployeeEmail string
	Department    string
	StartingHours int32
	AccruedHours  int32
}

// RequestLeaveInput creates a new leave request under advisory lock protection.
type RequestLeaveInput struct {
	ID               string
	Employee         EmployeeParams
	Policy           PolicyParams
	StartDate        string
	EndDate          string
	Hours            int32 // 0 = auto-calculate workingDays * 8
	Reason           string
	RequestedBy      string
	Now              time.Time
	EnforceMinNotice bool
}

// DecideLeaveInput approves or denies a pending leave request.
type DecideLeaveInput struct {
	RequestID    string
	Employee     EmployeeParams
	Policy       PolicyParams
	Decision     string // "approve" | "deny"
	DecisionNote string
	DecidedBy    string
	Now          time.Time
}

// CancelLeaveInput cancels a pending or approved leave request.
type CancelLeaveInput struct {
	RequestID   string
	Employee    EmployeeParams
	Note        string
	CancelledBy string
	Now         time.Time
}

// AdjustBalanceInput appends an immutable adjustment/accrual/carryover ledger row.
type AdjustBalanceInput struct {
	ID         string
	Employee   EmployeeParams
	Kind       string // "adjustment" | "accrual" | "carryover"
	DeltaHours int32
	Note       string
	RecordedBy string
	Now        time.Time
}

// RequestFilter filters leave_requests queries.
type RequestFilter struct {
	EmployeeUID string
	PolicyName  string
	Department  string
	Status      string
	From        string
	To          string
	Limit       int
}

// CalendarEntry is a leave request formatted for the team OOO timeline.
type CalendarEntry struct {
	ID           string `json:"id"`
	EmployeeUID  string `json:"employeeUid"`
	EmployeeName string `json:"employeeName"`
	ObjectName   string `json:"objectName,omitempty"`
	Department   string `json:"department"`
	PolicyName   string `json:"policyName"`
	LeaveType    string `json:"leaveType"`
	StartDate    string `json:"startDate"`
	EndDate      string `json:"endDate"`
	Hours        int32  `json:"hours"`
	Status       string `json:"status"`
}

// ConflictDay records one date where simultaneous OOO headcount meets or exceeds the threshold.
type ConflictDay struct {
	Date      string   `json:"date"`
	Count     int      `json:"count"`
	Employees []string `json:"employees"`
}

// DepartmentConflict summarizes overlap / coverage risk for a department across a date range.
type DepartmentConflict struct {
	Department    string        `json:"department"`
	MaxConcurrent int           `json:"maxConcurrent"`
	PeakDate      string        `json:"peakDate,omitempty"`
	ConflictDays  []ConflictDay `json:"conflictDays"`
	HasConflict   bool          `json:"hasConflict"`
}

// ExportEmployeeRow feeds the RFC-4180 CSV exporter.
type ExportEmployeeRow struct {
	ObjectName     string
	EmployeeName   string
	EmployeeEmail  string
	Department     string
	PolicyRef      string
	StartingHours  int32
	AccruedHours   int32
	AdjustedHours  int32
	UsedHours      int32
	PendingHours   int32
	AvailableHours int32
}
