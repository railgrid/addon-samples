/*
Copyright 2026 The Railgrid Contributors.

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

// Package recruiting holds the domain logic, exact integer metrics, validation,
// CSV export sanitization, and Postgres persistence for applicant tracking and
// structured interview scorecards.
package recruiting

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	recruitingv1alpha1 "github.com/railgrid/addon-samples/addons/recruiting/apis/v1alpha1"
)

// JobOpening lifecycle states.
const (
	JobStateDraft  = "draft"
	JobStateOpen   = "open"
	JobStatePaused = "paused"
	JobStateClosed = "closed"
)

// Candidate pipeline stages.
const (
	StageApplied   = "applied"
	StageScreen    = "screen"
	StageInterview = "interview"
	StageOnsite    = "onsite"
	StageOffer     = "offer"
	StageHired     = "hired"
	StageRejected  = "rejected"
	StageWithdrawn = "withdrawn"
)

// Interview recommendations.
const (
	RecStrongNo  = "strong_no"
	RecNo        = "no"
	RecYes       = "yes"
	RecStrongYes = "strong_yes"
)

// Sources.
const (
	SourceReferral = "referral"
	SourceInbound  = "inbound"
	SourceOutbound = "outbound"
	SourceAgency   = "agency"
	SourceInternal = "internal"
)

// ActivePipelineStages are the ordered linear hiring funnel stages.
var ActivePipelineStages = []string{
	StageApplied,
	StageScreen,
	StageInterview,
	StageOnsite,
	StageOffer,
	StageHired,
}

// AllStages lists every valid candidate stage including terminal exits.
var AllStages = []string{
	StageApplied,
	StageScreen,
	StageInterview,
	StageOnsite,
	StageOffer,
	StageHired,
	StageRejected,
	StageWithdrawn,
}

// AllSources lists every valid candidate source.
var AllSources = []string{
	SourceReferral,
	SourceInbound,
	SourceOutbound,
	SourceAgency,
	SourceInternal,
}

// AllJobStates lists every valid job opening state.
var AllJobStates = []string{
	JobStateDraft,
	JobStateOpen,
	JobStatePaused,
	JobStateClosed,
}

// AllRecommendations lists every valid scorecard recommendation.
var AllRecommendations = []string{
	RecStrongNo,
	RecNo,
	RecYes,
	RecStrongYes,
}

// DefaultRubricCriteria are applied when a JobOpening specifies no rubric criteria.
var DefaultRubricCriteria = []string{
	"Technical Depth",
	"System Design",
	"Collaboration",
	"Execution",
}

// Guard errors mapped to HTTP 409 Conflict by verbs and tools.
var (
	ErrDuplicateReviewer = errors.New("this reviewer has already submitted a scorecard for this candidate at this stage")
	ErrTerminalStage     = errors.New("candidate is in a terminal stage; set reopen=true to move them back into the pipeline")
	ErrHeadcountFull     = errors.New("hiring this candidate would exceed the job opening headcount; provide overrideReason to proceed")
)

// IsValidStage reports whether stage is a recognized pipeline stage.
func IsValidStage(stage string) bool {
	return slices.Contains(AllStages, stage)
}

// IsTerminalStage reports whether stage ends the candidate's active run.
func IsTerminalStage(stage string) bool {
	return stage == StageHired || stage == StageRejected || stage == StageWithdrawn
}

// IsValidJobState reports whether state is a recognized JobOpening state.
func IsValidJobState(state string) bool {
	return slices.Contains(AllJobStates, state)
}

// IsValidRecommendation reports whether rec is a recognized recommendation.
func IsValidRecommendation(rec string) bool {
	return slices.Contains(AllRecommendations, rec)
}

// IsValidSource reports whether source is a recognized candidate source.
func IsValidSource(source string) bool {
	return slices.Contains(AllSources, source)
}

// StageRank returns the 0-based funnel depth for active linear stages, or -1 for exits.
func StageRank(stage string) int {
	return slices.Index(ActivePipelineStages, stage)
}

// NormalizeCriteria cleans rubric criteria names and falls back to defaults.
func NormalizeCriteria(criteria []string) []string {
	out := make([]string, 0, len(criteria))
	seen := map[string]bool{}
	for _, raw := range criteria {
		c := strings.TrimSpace(raw)
		if c == "" {
			continue
		}
		key := strings.ToLower(c)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	if len(out) == 0 {
		out = make([]string, len(DefaultRubricCriteria))
		copy(out, DefaultRubricCriteria)
	}
	return out
}

// AvgScoreHundredths computes exact integer mean score * 100 (e.g. 375 for 3.75/4).
func AvgScoreHundredths(sum int64, count int32) int64 {
	if count <= 0 {
		return 0
	}
	return (sum * 100) / int64(count)
}

// AvgScoreFromSlice computes AvgScoreHundredths from individual integer scores.
func AvgScoreFromSlice(scores []int32) int64 {
	if len(scores) == 0 {
		return 0
	}
	var sum int64
	for _, s := range scores {
		sum += int64(s)
	}
	return AvgScoreHundredths(sum, int32(len(scores)))
}

// FormatScore formats hundredths as a two-decimal string without floats (e.g. 375 -> "3.75").
func FormatScore(hundredths int64) string {
	neg := hundredths < 0
	if neg {
		hundredths = -hundredths
	}
	whole := hundredths / 100
	frac := hundredths % 100
	prefix := ""
	if neg {
		prefix = "-"
	}
	return fmt.Sprintf("%s%d.%02d", prefix, whole, frac)
}

// ConversionBPS computes exact integer basis points (numerator * 10000 / denominator).
// Returns 0 when denominator <= 0.
func ConversionBPS(reached, total int64) int64 {
	if total <= 0 || reached <= 0 {
		return 0
	}
	if reached > total {
		return 10000
	}
	return (reached * 10000) / total
}

// FormatBPSPercent formats basis points as a percentage string without floats (e.g. 6250 -> "62.5%").
func FormatBPSPercent(bps int64) string {
	whole := bps / 100
	tenth := (bps % 100) / 10
	return fmt.Sprintf("%d.%d%%", whole, tenth)
}

// ParseFlexibleDate parses YYYY-MM-DD or RFC 3339 timestamps into UTC.
func ParseFlexibleDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

// DaysBetweenUTC returns whole UTC calendar days elapsed from -> to, clamped >= 0.
func DaysBetweenUTC(from, to time.Time) int32 {
	if from.IsZero() || to.IsZero() {
		return 0
	}
	fy, fm, fd := from.UTC().Date()
	ty, tm, td := to.UTC().Date()
	fDay := time.Date(fy, fm, fd, 0, 0, 0, 0, time.UTC)
	tDay := time.Date(ty, tm, td, 0, 0, 0, 0, time.UTC)
	if !tDay.After(fDay) {
		return 0
	}
	return int32(tDay.Sub(fDay) / (24 * time.Hour))
}

// ValidateStageTransition enforces terminal stage and headcount guards.
// hiredOtherCount is the number of OTHER candidates already hired for the job.
func ValidateStageTransition(fromStage, toStage string, reopen bool, hiredOtherCount, headcount int32, overrideReason string) error {
	toStage = strings.TrimSpace(toStage)
	if !IsValidStage(toStage) {
		return fmt.Errorf("stage %q must be one of: %s", toStage, strings.Join(AllStages, ", "))
	}
	if fromStage == "" {
		fromStage = StageApplied
	}
	if IsTerminalStage(fromStage) && fromStage != toStage && !reopen {
		return fmt.Errorf("%w (current stage: %s, requested: %s)", ErrTerminalStage, fromStage, toStage)
	}
	if toStage == StageHired && fromStage != StageHired {
		effectiveHeadcount := headcount
		if effectiveHeadcount <= 0 {
			effectiveHeadcount = 1
		}
		if hiredOtherCount >= effectiveHeadcount && strings.TrimSpace(overrideReason) == "" {
			return fmt.Errorf("%w (%d/%d filled)", ErrHeadcountFull, hiredOtherCount, effectiveHeadcount)
		}
	}
	return nil
}

// ValidateScorecardInput validates a structured interview scorecard submission.
func ValidateScorecardInput(in ScorecardInput) error {
	if strings.TrimSpace(in.CandidateUID) == "" {
		return errors.New("candidateUid is required")
	}
	if strings.TrimSpace(in.CandidateName) == "" {
		return errors.New("candidateName is required")
	}
	if strings.TrimSpace(in.JobName) == "" {
		return errors.New("jobName is required")
	}
	if !IsValidStage(in.Stage) {
		return fmt.Errorf("stage %q is not valid", in.Stage)
	}
	if strings.TrimSpace(in.InterviewerName) == "" {
		return errors.New("interviewerName is required")
	}
	email := strings.TrimSpace(in.InterviewerEmail)
	if email == "" || !strings.Contains(email, "@") || strings.ContainsAny(email, " \t\r\n") {
		return errors.New("interviewerEmail must be a valid email address")
	}
	if !IsValidRecommendation(in.Recommendation) {
		return fmt.Errorf("recommendation %q must be one of: %s", in.Recommendation, strings.Join(AllRecommendations, ", "))
	}
	if in.OverallScore < 1 || in.OverallScore > 4 {
		return errors.New("overallScore must be an integer between 1 and 4")
	}
	for criterion, score := range in.CriteriaScores {
		if strings.TrimSpace(criterion) == "" {
			return errors.New("criterion name cannot be empty")
		}
		if score < 1 || score > 4 {
			return fmt.Errorf("criterion score for %q must be an integer between 1 and 4", criterion)
		}
	}
	return nil
}

// AdvisoryKey hashes composite lock parts into a deterministic int64 for pg_advisory_xact_lock.
func AdvisoryKey(parts ...string) int64 {
	h := fnv.New64a()
	for i, p := range parts {
		if i > 0 {
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write([]byte(p))
	}
	return int64(h.Sum64())
}

// SanitizeCSVCell prevents CSV/spreadsheet formula injection (CWE-1236).
func SanitizeCSVCell(v string) string {
	if v == "" {
		return ""
	}
	trimmed := strings.TrimLeft(v, " \t\r\n")
	check := v[0]
	if len(trimmed) > 0 && (v[0] == ' ' || v[0] == '\t' || v[0] == '\r' || v[0] == '\n') {
		check = trimmed[0]
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + v
	}
	switch check {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + v
	default:
		return v
	}
}

// CandidateView is an enriched candidate representation returned by endpoints and tools.
type CandidateView struct {
	Name               string `json:"name"`
	UID                string `json:"uid,omitempty"`
	JobRef             string `json:"jobRef"`
	JobTitle           string `json:"jobTitle,omitempty"`
	JobCode            string `json:"jobCode,omitempty"`
	FullName           string `json:"fullName"`
	Email              string `json:"email"`
	Source             string `json:"source"`
	Stage              string `json:"stage"`
	CurrentCompany     string `json:"currentCompany,omitempty"`
	Location           string `json:"location,omitempty"`
	PortfolioURL       string `json:"portfolioUrl,omitempty"`
	Referrer           string `json:"referrer,omitempty"`
	AppliedAt          string `json:"appliedAt,omitempty"`
	StageEnteredAt     string `json:"stageEnteredAt,omitempty"`
	RejectionReason    string `json:"rejectionReason,omitempty"`
	Notes              string `json:"notes,omitempty"`
	ScorecardCount     int32  `json:"scorecardCount"`
	AvgScoreHundredths int64  `json:"avgScoreHundredths"`
	StrongYesCount     int32  `json:"strongYesCount"`
	NoHireCount        int32  `json:"noHireCount"`
	DaysInPipeline        int32  `json:"daysInPipeline"`
	DaysInStage           int32  `json:"daysInStage"`
	InterviewPacketDocRef string `json:"interviewPacketDocRef,omitempty"`
	OnboardingJourneyRef  string `json:"onboardingJourneyRef,omitempty"`
	ScheduledBookingRef   string `json:"scheduledBookingRef,omitempty"`
	RepositoryRef         string `json:"repositoryRef,omitempty"`
	PullRequestRef        string `json:"pullRequestRef,omitempty"`
	CreationTimestamp     string `json:"creationTimestamp,omitempty"`
}

// JobView is an enriched job opening representation returned by endpoints and tools.
type JobView struct {
	Name                 string   `json:"name"`
	Title                string   `json:"title"`
	Code                 string   `json:"code,omitempty"`
	Department           string   `json:"department,omitempty"`
	Location             string   `json:"location,omitempty"`
	EmploymentType       string   `json:"employmentType"`
	HiringManager        string   `json:"hiringManager,omitempty"`
	Recruiter            string   `json:"recruiter,omitempty"`
	State                string   `json:"state"`
	Headcount            int32    `json:"headcount"`
	SalaryMinCents       int64    `json:"salaryMinCents"`
	SalaryMaxCents       int64    `json:"salaryMaxCents"`
	OpenedAt             string   `json:"openedAt,omitempty"`
	TargetCloseDate      string   `json:"targetCloseDate,omitempty"`
	RubricCriteria       []string `json:"rubricCriteria"`
	Notes                string   `json:"notes,omitempty"`
	CandidateCount       int32            `json:"candidateCount"`
	ActiveCandidateCount int32            `json:"activeCandidateCount"`
	HiredCount           int32            `json:"hiredCount"`
	OfferCount           int32            `json:"offerCount"`
	ScorecardCount       int32            `json:"scorecardCount"`
	DaysOpen             int32            `json:"daysOpen"`
	AttainmentBPS        int64            `json:"attainmentBps"`
	StageCounts          map[string]int32 `json:"stageCounts"`
}

// FunnelStep captures stage volume, exact integer conversion BPS, and time-in-stage stats.
type FunnelStep struct {
	Stage             string `json:"stage"`
	CurrentCount      int32  `json:"currentCount"`
	ReachedCount      int32  `json:"reachedCount"`
	ConversionBPS     int64  `json:"conversionBps"`
	StepConversionBPS int64  `json:"stepConversionBps"`
	AvgDaysInStage    int32  `json:"avgDaysInStage"`
	MaxDaysInStage    int32  `json:"maxDaysInStage"`
}

// SourceCount summarizes candidates by sourcing channel.
type SourceCount struct {
	Source   string `json:"source"`
	Count    int32  `json:"count"`
	ShareBPS int64  `json:"shareBps"`
}

// OverviewKPIs summarizes top-line workspace recruiting metrics.
type OverviewKPIs struct {
	OpenJobs           int32 `json:"openJobs"`
	TotalJobs          int32 `json:"totalJobs"`
	ActiveCandidates   int32 `json:"activeCandidates"`
	TotalCandidates    int32 `json:"totalCandidates"`
	ScorecardCount     int32 `json:"scorecardCount"`
	OffersExtended     int32 `json:"offersExtended"`
	HiredCount         int32 `json:"hiredCount"`
	TotalHeadcount     int32 `json:"totalHeadcount"`
	AttainmentBPS      int64 `json:"attainmentBps"`
	AvgDaysInStage     int32 `json:"avgDaysInStage"`
	AvgDaysInPipeline  int32 `json:"avgDaysInPipeline"`
	AvgScoreHundredths int64 `json:"avgScoreHundredths"`
}

// Overview is returned by GET /overview.
type Overview struct {
	KPIs             OverviewKPIs    `json:"kpis"`
	PipelineFunnel   []FunnelStep    `json:"pipelineFunnel"`
	SourceBreakdown  []SourceCount   `json:"sourceBreakdown"`
	Openings         []JobView       `json:"openings"`
	RecentCandidates []CandidateView `json:"recentCandidates"`
	RejectedCount    int32           `json:"rejectedCount"`
	WithdrawnCount   int32           `json:"withdrawnCount"`
}

// PipelineColumn groups candidates currently in one stage.
type PipelineColumn struct {
	Stage      string          `json:"stage"`
	Count      int32           `json:"count"`
	Candidates []CandidateView `json:"candidates"`
}

// PipelineBoard is returned by GET /pipeline and get_pipeline_funnel.
type PipelineBoard struct {
	SelectedJob string           `json:"selectedJob,omitempty"`
	Jobs        []JobView        `json:"jobs"`
	Funnel      []FunnelStep     `json:"funnel"`
	Stages      []PipelineColumn `json:"stages"`
	Total       int32            `json:"total"`
}

// CriterionAverage holds the exact integer mean (hundredths) for one rubric criterion.
type CriterionAverage struct {
	Criterion          string `json:"criterion"`
	Count              int32  `json:"count"`
	AvgScoreHundredths int64  `json:"avgScoreHundredths"`
}

// RecommendationBreakdown counts recommendations across scorecards.
type RecommendationBreakdown struct {
	StrongYes int32 `json:"strongYes"`
	Yes       int32 `json:"yes"`
	No        int32 `json:"no"`
	StrongNo  int32 `json:"strongNo"`
}

// BuildCandidateView projects a Candidate CRD + score stats + optional JobOpening into a view.
func BuildCandidateView(c *recruitingv1alpha1.Candidate, job *recruitingv1alpha1.JobOpening, stats CandidateScoreStats, now time.Time) CandidateView {
	stage := c.Spec.Stage
	if stage == "" {
		stage = StageApplied
	}
	source := c.Spec.Source
	if source == "" {
		source = SourceInbound
	}
	created := c.CreationTimestamp.Time.UTC()
	appliedTime, ok := ParseFlexibleDate(c.Spec.AppliedAt)
	if !ok {
		appliedTime = created
	}
	stageTime, ok := ParseFlexibleDate(c.Spec.StageEnteredAt)
	if !ok {
		stageTime = appliedTime
	}
	v := CandidateView{
		Name:                  c.Name,
		UID:                   string(c.UID),
		JobRef:                c.Spec.JobRef,
		FullName:              c.Spec.FullName,
		Email:                 c.Spec.Email,
		Source:                source,
		Stage:                 stage,
		CurrentCompany:        c.Spec.CurrentCompany,
		Location:              c.Spec.Location,
		PortfolioURL:          c.Spec.PortfolioURL,
		Referrer:              c.Spec.Referrer,
		AppliedAt:             c.Spec.AppliedAt,
		StageEnteredAt:        c.Spec.StageEnteredAt,
		RejectionReason:       c.Spec.RejectionReason,
		Notes:                 c.Spec.Notes,
		ScorecardCount:        stats.Count,
		AvgScoreHundredths:    AvgScoreHundredths(stats.ScoreSum, stats.Count),
		StrongYesCount:        stats.StrongYesCount,
		NoHireCount:           stats.NoHireCount,
		DaysInPipeline:        DaysBetweenUTC(appliedTime, now),
		DaysInStage:           DaysBetweenUTC(stageTime, now),
		InterviewPacketDocRef: c.Spec.InterviewPacketDocRef,
		OnboardingJourneyRef:  c.Spec.OnboardingJourneyRef,
		ScheduledBookingRef:   c.Spec.ScheduledBookingRef,
		RepositoryRef:         c.Spec.RepositoryRef,
		PullRequestRef:        c.Spec.PullRequestRef,
	}
	if !created.IsZero() {
		v.CreationTimestamp = created.Format(time.RFC3339)
		if v.AppliedAt == "" {
			v.AppliedAt = created.Format("2006-01-02")
		}
		if v.StageEnteredAt == "" {
			v.StageEnteredAt = v.AppliedAt
		}
	}
	if job != nil {
		v.JobTitle = job.Spec.Title
		v.JobCode = job.Spec.Code
	}
	return v
}

// BuildJobView projects a JobOpening CRD with live candidate & scorecard counts.
func BuildJobView(j *recruitingv1alpha1.JobOpening, candidates []*recruitingv1alpha1.Candidate, scorecardCount int32, now time.Time) JobView {
	state := j.Spec.State
	if state == "" {
		state = JobStateOpen
	}
	emp := j.Spec.EmploymentType
	if emp == "" {
		emp = "full_time"
	}
	headcount := j.Spec.Headcount
	if headcount <= 0 {
		headcount = 1
	}
	openedTime, ok := ParseFlexibleDate(j.Spec.OpenedAt)
	if !ok {
		openedTime = j.CreationTimestamp.Time.UTC()
	}
	var total, active, hired, offers int32
	stageCounts := make(map[string]int32, len(AllStages))
	for _, c := range candidates {
		if c.Spec.JobRef != j.Name {
			continue
		}
		total++
		stage := c.Spec.Stage
		if stage == "" {
			stage = StageApplied
		}
		stageCounts[stage]++
		if !IsTerminalStage(stage) {
			active++
		}
		if stage == StageHired {
			hired++
		}
		if stage == StageOffer {
			offers++
		}
	}
	openedStr := j.Spec.OpenedAt
	if openedStr == "" && !openedTime.IsZero() {
		openedStr = openedTime.Format("2006-01-02")
	}
	return JobView{
		Name:                 j.Name,
		Title:                j.Spec.Title,
		Code:                 j.Spec.Code,
		Department:           j.Spec.Department,
		Location:             j.Spec.Location,
		EmploymentType:       emp,
		HiringManager:        j.Spec.HiringManager,
		Recruiter:            j.Spec.Recruiter,
		State:                state,
		Headcount:            headcount,
		SalaryMinCents:       j.Spec.SalaryMinCents,
		SalaryMaxCents:       j.Spec.SalaryMaxCents,
		OpenedAt:             openedStr,
		TargetCloseDate:      j.Spec.TargetCloseDate,
		RubricCriteria:       NormalizeCriteria(j.Spec.RubricCriteria),
		Notes:                j.Spec.Notes,
		CandidateCount:       total,
		ActiveCandidateCount: active,
		HiredCount:           hired,
		OfferCount:           offers,
		ScorecardCount:       scorecardCount,
		DaysOpen:             DaysBetweenUTC(openedTime, now),
		AttainmentBPS:        ConversionBPS(int64(hired), int64(headcount)),
		StageCounts:          stageCounts,
	}
}

// ComputeFunnel computes linear stage funnel conversion BPS and time-in-stage stats.
// Every active/hired candidate at stage rank >= r counts as having reached rank r.
// Rejected/withdrawn candidates count in "applied" so the top-of-funnel denominator stays truthful.
func ComputeFunnel(candidates []CandidateView) []FunnelStep {
	currentCounts := make([]int32, len(ActivePipelineStages))
	reachedCounts := make([]int32, len(ActivePipelineStages))
	stageDaySums := make([]int64, len(ActivePipelineStages))
	stageDayMax := make([]int32, len(ActivePipelineStages))
	total := int32(len(candidates))

	for _, c := range candidates {
		rank := StageRank(c.Stage)
		if rank < 0 {
			// Terminal exit (rejected/withdrawn): still entered at Applied.
			reachedCounts[0]++
			continue
		}
		currentCounts[rank]++
		stageDaySums[rank] += int64(c.DaysInStage)
		if c.DaysInStage > stageDayMax[rank] {
			stageDayMax[rank] = c.DaysInStage
		}
		for i := 0; i <= rank; i++ {
			reachedCounts[i]++
		}
	}

	steps := make([]FunnelStep, len(ActivePipelineStages))
	for i, stage := range ActivePipelineStages {
		stepBPS := int64(0)
		if i == 0 {
			if total > 0 {
				stepBPS = 10000
			}
		} else {
			stepBPS = ConversionBPS(int64(reachedCounts[i]), int64(reachedCounts[i-1]))
		}
		var avgDays int32
		if currentCounts[i] > 0 {
			avgDays = int32(stageDaySums[i] / int64(currentCounts[i]))
		}
		steps[i] = FunnelStep{
			Stage:             stage,
			CurrentCount:      currentCounts[i],
			ReachedCount:      reachedCounts[i],
			ConversionBPS:     ConversionBPS(int64(reachedCounts[i]), int64(total)),
			StepConversionBPS: stepBPS,
			AvgDaysInStage:    avgDays,
			MaxDaysInStage:    stageDayMax[i],
		}
	}
	return steps
}

// ComputeOverview builds the full /overview payload using exact integer arithmetic.
func ComputeOverview(
	jobs []*recruitingv1alpha1.JobOpening,
	candidates []*recruitingv1alpha1.Candidate,
	statsByUID map[string]CandidateScoreStats,
	jobScorecardCounts map[string]int32,
	now time.Time,
) Overview {
	jobMap := make(map[string]*recruitingv1alpha1.JobOpening, len(jobs))
	openings := make([]JobView, 0, len(jobs))
	var openJobs, totalHeadcount int32
	for _, j := range jobs {
		jobMap[j.Name] = j
		jv := BuildJobView(j, candidates, jobScorecardCounts[j.Name], now)
		openings = append(openings, jv)
		if jv.State == JobStateOpen {
			openJobs++
			totalHeadcount += jv.Headcount
		}
	}
	sort.Slice(openings, func(i, j int) bool {
		if openings[i].State != openings[j].State {
			return stateSortOrder(openings[i].State) < stateSortOrder(openings[j].State)
		}
		return openings[i].Title < openings[j].Title
	})

	views := make([]CandidateView, 0, len(candidates))
	sourceMap := map[string]int32{}
	var activeCount, offerCount, hiredCount, rejectedCount, withdrawnCount int32
	var totalStageDays, totalPipelineDays int64
	var totalScoreSum int64
	var totalScorecards int32

	for _, c := range candidates {
		st := statsByUID[string(c.UID)]
		v := BuildCandidateView(c, jobMap[c.Spec.JobRef], st, now)
		views = append(views, v)
		sourceMap[v.Source]++
		if !IsTerminalStage(v.Stage) {
			activeCount++
			totalStageDays += int64(v.DaysInStage)
		}
		totalPipelineDays += int64(v.DaysInPipeline)
		switch v.Stage {
		case StageOffer:
			offerCount++
		case StageHired:
			hiredCount++
		case StageRejected:
			rejectedCount++
		case StageWithdrawn:
			withdrawnCount++
		}
		totalScoreSum += st.ScoreSum
		totalScorecards += st.Count
	}

	// Sort recent candidates by most recently entered stage / applied date desc.
	sort.Slice(views, func(i, j int) bool {
		if views[i].StageEnteredAt != views[j].StageEnteredAt {
			return views[i].StageEnteredAt > views[j].StageEnteredAt
		}
		if views[i].AppliedAt != views[j].AppliedAt {
			return views[i].AppliedAt > views[j].AppliedAt
		}
		return views[i].FullName < views[j].FullName
	})

	sources := make([]SourceCount, 0, len(AllSources))
	for _, src := range AllSources {
		cnt := sourceMap[src]
		if cnt == 0 {
			continue
		}
		sources = append(sources, SourceCount{
			Source:   src,
			Count:    cnt,
			ShareBPS: ConversionBPS(int64(cnt), int64(len(views))),
		})
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].Count != sources[j].Count {
			return sources[i].Count > sources[j].Count
		}
		return sources[i].Source < sources[j].Source
	})

	var avgDaysInStage, avgDaysInPipeline int32
	if activeCount > 0 {
		avgDaysInStage = int32(totalStageDays / int64(activeCount))
	}
	if len(views) > 0 {
		avgDaysInPipeline = int32(totalPipelineDays / int64(len(views)))
	}

	return Overview{
		KPIs: OverviewKPIs{
			OpenJobs:           openJobs,
			TotalJobs:          int32(len(jobs)),
			ActiveCandidates:   activeCount,
			TotalCandidates:    int32(len(views)),
			ScorecardCount:     totalScorecards,
			OffersExtended:     offerCount,
			HiredCount:         hiredCount,
			TotalHeadcount:     totalHeadcount,
			AttainmentBPS:      ConversionBPS(int64(hiredCount), int64(totalHeadcount)),
			AvgDaysInStage:     avgDaysInStage,
			AvgDaysInPipeline:  avgDaysInPipeline,
			AvgScoreHundredths: AvgScoreHundredths(totalScoreSum, totalScorecards),
		},
		PipelineFunnel:   ComputeFunnel(views),
		SourceBreakdown:  sources,
		Openings:         openings,
		RecentCandidates: views,
		RejectedCount:    rejectedCount,
		WithdrawnCount:   withdrawnCount,
	}
}

func stateSortOrder(state string) int {
	switch state {
	case JobStateOpen:
		return 0
	case JobStatePaused:
		return 1
	case JobStateDraft:
		return 2
	default:
		return 3
	}
}

// ComputePipeline groups candidates by stage for the Kanban / funnel board.
func ComputePipeline(
	jobs []*recruitingv1alpha1.JobOpening,
	candidates []*recruitingv1alpha1.Candidate,
	statsByUID map[string]CandidateScoreStats,
	jobScorecardCounts map[string]int32,
	jobFilter string,
	now time.Time,
) PipelineBoard {
	jobMap := make(map[string]*recruitingv1alpha1.JobOpening, len(jobs))
	jobViews := make([]JobView, 0, len(jobs))
	for _, j := range jobs {
		jobMap[j.Name] = j
		jobViews = append(jobViews, BuildJobView(j, candidates, jobScorecardCounts[j.Name], now))
	}
	sort.Slice(jobViews, func(i, j int) bool { return jobViews[i].Title < jobViews[j].Title })

	filtered := make([]CandidateView, 0, len(candidates))
	byStage := make(map[string][]CandidateView, len(AllStages))
	for _, s := range AllStages {
		byStage[s] = []CandidateView{}
	}
	for _, c := range candidates {
		if jobFilter != "" && c.Spec.JobRef != jobFilter {
			continue
		}
		v := BuildCandidateView(c, jobMap[c.Spec.JobRef], statsByUID[string(c.UID)], now)
		filtered = append(filtered, v)
		byStage[v.Stage] = append(byStage[v.Stage], v)
	}
	for _, s := range AllStages {
		list := byStage[s]
		sort.Slice(list, func(i, j int) bool {
			if list[i].AvgScoreHundredths != list[j].AvgScoreHundredths {
				return list[i].AvgScoreHundredths > list[j].AvgScoreHundredths
			}
			return list[i].FullName < list[j].FullName
		})
		byStage[s] = list
	}
	cols := make([]PipelineColumn, 0, len(AllStages))
	for _, s := range AllStages {
		cols = append(cols, PipelineColumn{
			Stage:      s,
			Count:      int32(len(byStage[s])),
			Candidates: byStage[s],
		})
	}
	return PipelineBoard{
		SelectedJob: jobFilter,
		Jobs:        jobViews,
		Funnel:      ComputeFunnel(filtered),
		Stages:      cols,
		Total:       int32(len(filtered)),
	}
}

// ComputeCriterionAverages computes exact integer hundredths averages per rubric criterion.
func ComputeCriterionAverages(scorecards []Scorecard, rubricCriteria []string) []CriterionAverage {
	order := NormalizeCriteria(rubricCriteria)
	sums := map[string]int64{}
	counts := map[string]int32{}
	labels := map[string]string{}
	for _, c := range order {
		labels[strings.ToLower(c)] = c
	}
	for _, sc := range scorecards {
		for k, v := range sc.CriteriaScores {
			key := strings.ToLower(strings.TrimSpace(k))
			if key == "" || v < 1 || v > 4 {
				continue
			}
			if _, ok := labels[key]; !ok {
				labels[key] = strings.TrimSpace(k)
				order = append(order, labels[key])
			}
			sums[key] += int64(v)
			counts[key]++
		}
	}
	out := make([]CriterionAverage, 0, len(order))
	for _, label := range order {
		key := strings.ToLower(label)
		cnt := counts[key]
		out = append(out, CriterionAverage{
			Criterion:          label,
			Count:              cnt,
			AvgScoreHundredths: AvgScoreHundredths(sums[key], cnt),
		})
	}
	return out
}

// ConsensusSummary captures structured hiring committee consensus computed purely from integer scorecard metrics.
type ConsensusSummary struct {
	Verdict            string `json:"verdict"`
	Label              string `json:"label"`
	ScorecardCount     int32  `json:"scorecardCount"`
	AvgScoreHundredths int64  `json:"avgScoreHundredths"`
	StrongYesCount     int32  `json:"strongYesCount"`
	YesCount           int32  `json:"yesCount"`
	NoCount            int32  `json:"noCount"`
	StrongNoCount      int32  `json:"strongNoCount"`
}

// ComputeConsensus derives Strong Hire / Hire / Mixed / No Hire / Pending verdict from scorecards.
func ComputeConsensus(scorecards []Scorecard) ConsensusSummary {
	b := ComputeRecommendationBreakdown(scorecards)
	var sum int64
	for _, sc := range scorecards {
		sum += int64(sc.OverallScore)
	}
	cnt := int32(len(scorecards))
	avg := AvgScoreHundredths(sum, cnt)
	positive := b.StrongYes + b.Yes
	negative := b.No + b.StrongNo

	verdict := "pending"
	label := "Pending"
	if cnt > 0 {
		switch {
		case avg >= 350 && negative == 0 && b.StrongYes >= 1:
			verdict = "strong_hire"
			label = "Strong Hire"
		case avg >= 300 && positive > negative:
			verdict = "hire"
			label = "Hire"
		case avg < 250 || negative > positive:
			verdict = "no_hire"
			label = "No Hire"
		default:
			verdict = "mixed"
			label = "Mixed"
		}
	}
	return ConsensusSummary{
		Verdict:            verdict,
		Label:              label,
		ScorecardCount:     cnt,
		AvgScoreHundredths: avg,
		StrongYesCount:     b.StrongYes,
		YesCount:           b.Yes,
		NoCount:            b.No,
		StrongNoCount:      b.StrongNo,
	}
}

// ComputeRecommendationBreakdown counts each recommendation level.
func ComputeRecommendationBreakdown(scorecards []Scorecard) RecommendationBreakdown {
	var b RecommendationBreakdown
	for _, sc := range scorecards {
		switch sc.Recommendation {
		case RecStrongYes:
			b.StrongYes++
		case RecYes:
			b.Yes++
		case RecNo:
			b.No++
		case RecStrongNo:
			b.StrongNo++
		}
	}
	return b
}

// BuildCandidatesCSV encodes candidate pipeline rows as RFC-4180 CSV with CWE-1236 neutralization.
func BuildCandidatesCSV(candidates []CandidateView) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"object_name", "full_name", "email", "job_ref", "job_title", "stage",
		"source", "current_company", "location", "referrer", "scorecard_count",
		"avg_score", "strong_yes_count", "no_hire_count", "days_in_pipeline",
		"days_in_stage", "applied_at", "stage_entered_at", "rejection_reason",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, c := range candidates {
		avg := ""
		if c.ScorecardCount > 0 {
			avg = FormatScore(c.AvgScoreHundredths)
		}
		row := []string{
			SanitizeCSVCell(c.Name),
			SanitizeCSVCell(c.FullName),
			SanitizeCSVCell(c.Email),
			SanitizeCSVCell(c.JobRef),
			SanitizeCSVCell(c.JobTitle),
			SanitizeCSVCell(c.Stage),
			SanitizeCSVCell(c.Source),
			SanitizeCSVCell(c.CurrentCompany),
			SanitizeCSVCell(c.Location),
			SanitizeCSVCell(c.Referrer),
			strconv.Itoa(int(c.ScorecardCount)),
			avg,
			strconv.Itoa(int(c.StrongYesCount)),
			strconv.Itoa(int(c.NoHireCount)),
			strconv.Itoa(int(c.DaysInPipeline)),
			strconv.Itoa(int(c.DaysInStage)),
			SanitizeCSVCell(c.AppliedAt),
			SanitizeCSVCell(c.StageEnteredAt),
			SanitizeCSVCell(c.RejectionReason),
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
