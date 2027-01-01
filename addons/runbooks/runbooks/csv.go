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

package runbooks

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"unicode"
)

// SanitizeCSVCell neutralizes spreadsheet formula injection (CWE-1236) by
// prefixing cells that start with =, +, -, @, tab, CR, LF, or leading
// whitespace followed by any formula trigger character (=, +, -, @, \t, \r, \n)
// with a single quote.
func SanitizeCSVCell(value string) string {
	if value == "" {
		return ""
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + value
	}
	afterSpaces := strings.TrimLeft(value, " ")
	if afterSpaces != "" {
		switch afterSpaces[0] {
		case '=', '+', '-', '@', '\t', '\r', '\n':
			return "'" + value
		}
	}
	trimmed := strings.TrimLeftFunc(value, unicode.IsSpace)
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + value
		}
	}
	return value
}

// ExportHistoryCSV writes an RFC-4180 CSV with CWE-1236 formula neutralization
// for execution history rows.
func ExportHistoryCSV(rows []HistoryItem) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.UseCRLF = true

	header := []string{
		"Execution",
		"Runbook",
		"Title",
		"Service",
		"Severity",
		"Category",
		"Environment",
		"State",
		"IncidentRef",
		"TriggeredBy",
		"ProgressPct",
		"CompletedSteps",
		"SkippedSteps",
		"FailedSteps",
		"TotalSteps",
		"DurationSeconds",
		"EstimatedMinutes",
		"SLAVarianceSeconds",
		"StartedAt",
		"FinishedAt",
		"Summary",
		"AbortReason",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}

	for _, item := range rows {
		record := []string{
			SanitizeCSVCell(item.Name),
			SanitizeCSVCell(item.RunbookRef),
			SanitizeCSVCell(item.Title),
			SanitizeCSVCell(item.Service),
			SanitizeCSVCell(item.Severity),
			SanitizeCSVCell(item.Category),
			SanitizeCSVCell(item.Environment),
			SanitizeCSVCell(item.State),
			SanitizeCSVCell(item.IncidentRef),
			SanitizeCSVCell(item.TriggeredBy),
			FormatBpsPercent(item.ProgressBps),
			strconv.FormatInt(int64(item.CompletedSteps), 10),
			strconv.FormatInt(int64(item.SkippedSteps), 10),
			strconv.FormatInt(int64(item.FailedSteps), 10),
			strconv.FormatInt(int64(item.TotalSteps), 10),
			strconv.FormatInt(item.DurationSeconds, 10),
			strconv.FormatInt(int64(item.EstimatedMinutes), 10),
			strconv.FormatInt(item.SLAVarianceSeconds, 10),
			SanitizeCSVCell(item.StartedAt),
			SanitizeCSVCell(item.FinishedAt),
			SanitizeCSVCell(item.Summary),
			SanitizeCSVCell(item.AbortReason),
		}
		if err := w.Write(record); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportExecutionStepsCSV writes an RFC-4180 CSV with CWE-1236 formula
// neutralization for a single execution's ordered steps.
func ExportExecutionStepsCSV(executionName string, steps []StepRun) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.UseCRLF = true

	header := []string{
		"Execution",
		"StepOrder",
		"StepID",
		"Title",
		"OwnerRole",
		"Status",
		"RequiresApproval",
		"ExpectedMinutes",
		"DurationSeconds",
		"Operator",
		"StartedAt",
		"FinishedAt",
		"OutputNote",
		"OverrideReason",
		"Command",
		"RollbackNote",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}

	for _, s := range steps {
		started, finished := "", ""
		if s.StartedAt != nil {
			started = s.StartedAt.UTC().Format("2006-01-02T15:04:05Z")
		}
		if s.FinishedAt != nil {
			finished = s.FinishedAt.UTC().Format("2006-01-02T15:04:05Z")
		}
		record := []string{
			SanitizeCSVCell(executionName),
			strconv.Itoa(int(s.StepOrder)),
			SanitizeCSVCell(s.StepID),
			SanitizeCSVCell(s.Title),
			SanitizeCSVCell(s.OwnerRole),
			SanitizeCSVCell(s.Status),
			strconv.FormatBool(s.RequiresApproval),
			strconv.Itoa(int(s.ExpectedMinutes)),
			strconv.FormatInt(s.DurationSeconds, 10),
			SanitizeCSVCell(s.Operator),
			SanitizeCSVCell(started),
			SanitizeCSVCell(finished),
			SanitizeCSVCell(s.OutputNote),
			SanitizeCSVCell(s.OverrideReason),
			SanitizeCSVCell(s.Command),
			SanitizeCSVCell(s.RollbackNote),
		}
		if err := w.Write(record); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
