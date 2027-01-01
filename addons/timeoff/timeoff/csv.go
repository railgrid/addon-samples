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
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
)

// SanitizeCSVCell neutralizes spreadsheet formula injection (CWE-1236) by
// prefixing values beginning with '=', '+', '-', '@', '\t', or '\r' with a
// leading single quote.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		return s
	}
}

// FormatCSV produces a strict RFC-4180 CSV (uniform column count, CRLF line
// endings) containing employee balances and/or leave requests with CWE-1236
// formula neutralization applied to all text fields.
// kind may be "balances", "requests", or "all" (default).
func FormatCSV(kind string, employees []ExportEmployeeRow, requests []LeaveRequest) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.UseCRLF = true

	writeBalances := kind == "" || kind == "all" || kind == "balances"
	writeRequests := kind == "" || kind == "all" || kind == "requests"

	if writeBalances && !writeRequests {
		header := []string{
			"record_type", "employee_object", "employee_name", "employee_email",
			"department", "policy_ref", "starting_hours", "accrued_hours",
			"adjusted_hours", "used_hours", "pending_hours", "available_hours",
		}
		if err := w.Write(header); err != nil {
			return nil, err
		}
		for _, e := range employees {
			row := []string{
				"balance",
				SanitizeCSVCell(e.ObjectName),
				SanitizeCSVCell(e.EmployeeName),
				SanitizeCSVCell(e.EmployeeEmail),
				SanitizeCSVCell(e.Department),
				SanitizeCSVCell(e.PolicyRef),
				strconv.FormatInt(int64(e.StartingHours), 10),
				strconv.FormatInt(int64(e.AccruedHours), 10),
				strconv.FormatInt(int64(e.AdjustedHours), 10),
				strconv.FormatInt(int64(e.UsedHours), 10),
				strconv.FormatInt(int64(e.PendingHours), 10),
				strconv.FormatInt(int64(e.AvailableHours), 10),
			}
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
	} else if writeRequests && !writeBalances {
		header := []string{
			"record_type", "request_id", "employee_name", "employee_email",
			"department", "policy_name", "leave_type", "start_date", "end_date",
			"hours", "status", "reason", "decision_note", "decided_by",
		}
		if err := w.Write(header); err != nil {
			return nil, err
		}
		for _, r := range requests {
			row := []string{
				"request",
				SanitizeCSVCell(r.ID),
				SanitizeCSVCell(r.EmployeeName),
				SanitizeCSVCell(r.EmployeeEmail),
				SanitizeCSVCell(r.Department),
				SanitizeCSVCell(r.PolicyName),
				SanitizeCSVCell(r.LeaveType),
				SanitizeCSVCell(r.StartDate),
				SanitizeCSVCell(r.EndDate),
				strconv.FormatInt(int64(r.Hours), 10),
				SanitizeCSVCell(r.Status),
				SanitizeCSVCell(strings.ReplaceAll(r.Reason, "\r\n", " ")),
				SanitizeCSVCell(strings.ReplaceAll(r.DecisionNote, "\r\n", " ")),
				SanitizeCSVCell(r.DecidedBy),
			}
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
	} else {
		// Unified RFC-4180 schema so every row shares identical column count.
		header := []string{
			"record_type", "id", "employee_name", "employee_email",
			"department", "policy_ref", "leave_type",
			"starting_hours", "accrued_hours", "adjusted_hours",
			"used_hours", "pending_hours", "available_hours",
			"start_date", "end_date", "hours", "status",
			"reason", "decision_note", "decided_by",
		}
		if err := w.Write(header); err != nil {
			return nil, err
		}
		for _, e := range employees {
			row := []string{
				"balance",
				SanitizeCSVCell(e.ObjectName),
				SanitizeCSVCell(e.EmployeeName),
				SanitizeCSVCell(e.EmployeeEmail),
				SanitizeCSVCell(e.Department),
				SanitizeCSVCell(e.PolicyRef),
				"",
				strconv.FormatInt(int64(e.StartingHours), 10),
				strconv.FormatInt(int64(e.AccruedHours), 10),
				strconv.FormatInt(int64(e.AdjustedHours), 10),
				strconv.FormatInt(int64(e.UsedHours), 10),
				strconv.FormatInt(int64(e.PendingHours), 10),
				strconv.FormatInt(int64(e.AvailableHours), 10),
				"", "", "", "", "", "", "",
			}
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
		for _, r := range requests {
			row := []string{
				"request",
				SanitizeCSVCell(r.ID),
				SanitizeCSVCell(r.EmployeeName),
				SanitizeCSVCell(r.EmployeeEmail),
				SanitizeCSVCell(r.Department),
				SanitizeCSVCell(r.PolicyName),
				SanitizeCSVCell(r.LeaveType),
				"", "", "", "", "", "",
				SanitizeCSVCell(r.StartDate),
				SanitizeCSVCell(r.EndDate),
				strconv.FormatInt(int64(r.Hours), 10),
				SanitizeCSVCell(r.Status),
				SanitizeCSVCell(strings.ReplaceAll(r.Reason, "\r\n", " ")),
				SanitizeCSVCell(strings.ReplaceAll(r.DecisionNote, "\r\n", " ")),
				SanitizeCSVCell(r.DecidedBy),
			}
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
