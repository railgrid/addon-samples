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

// Package experiments implements deterministic SHA-256 bucketing, frequentist
// two-proportion z-test statistics, chi-squared Sample Ratio Mismatch (SRM)
// detection, lifecycle state machine rules, and workspace-scoped PostgreSQL
// persistence for the experiments add-on.
package experiments

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
)

// DefaultConfidenceLevel is used when an experiment leaves ConfidenceLevel unset.
const DefaultConfidenceLevel = 0.95

// DefaultSRMMinSample is the minimum total exposures before SRM warnings fire.
const DefaultSRMMinSample int64 = 100

// DefaultSRMPThreshold is the industry-standard p-value threshold for SRM alerts.
const DefaultSRMPThreshold = 0.001

// AssignmentResult is returned by deterministic SHA-256 bucketing.
type AssignmentResult struct {
	ExperimentName string `json:"experimentName"`
	SubjectID      string `json:"subjectId"`
	AllocationPct  int    `json:"allocationPct"`
	Bucket         int    `json:"bucket"` // 0..9999 basis points
	InExperiment   bool   `json:"inExperiment"`
	VariantKey     string `json:"variantKey,omitempty"`
	VariantName    string `json:"variantName,omitempty"`
}

// AssignVariant deterministically assigns subjectID to an experiment arm using
// SHA-256. The allocation decision and variant selection use separate domain
// prefixes so ramping traffic allocation up preserves existing variant assignments
// and never correlates bucket position with variant index.
func AssignVariant(hashSalt, experimentName, subjectID string, allocationPct int, variants []experimentsv1alpha1.VariantSpec) AssignmentResult {
	if allocationPct < 0 {
		allocationPct = 0
	} else if allocationPct > 100 {
		allocationPct = 100
	}
	res := AssignmentResult{
		ExperimentName: experimentName,
		SubjectID:      subjectID,
		AllocationPct:  allocationPct,
	}

	allocSum := sha256.Sum256([]byte(hashSalt + "\x00" + experimentName + "\x00alloc\x00" + subjectID))
	bucket := int(binary.BigEndian.Uint64(allocSum[:8]) % 10000)
	res.Bucket = bucket

	if allocationPct == 0 || bucket >= allocationPct*100 || len(variants) == 0 {
		return res
	}

	var totalWeight uint64
	for _, v := range variants {
		if v.Weight > 0 {
			totalWeight += uint64(v.Weight)
		}
	}
	if totalWeight == 0 {
		return res
	}

	varSum := sha256.Sum256([]byte(hashSalt + "\x00" + experimentName + "\x00variant\x00" + subjectID))
	slot := binary.BigEndian.Uint64(varSum[:8]) % totalWeight
	var cumulative uint64
	for _, v := range variants {
		if v.Weight <= 0 {
			continue
		}
		cumulative += uint64(v.Weight)
		if slot < cumulative {
			res.InExperiment = true
			res.VariantKey = v.Key
			res.VariantName = v.Name
			return res
		}
	}
	// Unreachable for positive totalWeight, fallback to last positive-weight variant.
	last := variants[len(variants)-1]
	res.InExperiment = true
	res.VariantKey = last.Key
	res.VariantName = last.Name
	return res
}

// VariantComparison contains exact two-proportion z-test statistics comparing a
// treatment variant against the control baseline.
type VariantComparison struct {
	ControlExposures    int64   `json:"controlExposures"`
	ControlConversions  int64   `json:"controlConversions"`
	TreatExposures      int64   `json:"treatExposures"`
	TreatConversions    int64   `json:"treatConversions"`
	ControlRate         float64 `json:"controlRate"`
	TreatRate           float64 `json:"treatRate"`
	ControlRatePct      float64 `json:"controlRatePct"`
	TreatRatePct        float64 `json:"treatRatePct"`
	AbsoluteLift        float64 `json:"absoluteLift"`
	AbsoluteLiftPct     float64 `json:"absoluteLiftPct"`
	RelativeLiftPct     float64 `json:"relativeLiftPct"`
	ZScore              float64 `json:"zScore"`
	PValue              float64 `json:"pValue"`
	CILow               float64 `json:"ciLow"`
	CIHigh              float64 `json:"ciHigh"`
	CILowPct            float64 `json:"ciLowPct"`
	CIHighPct           float64 `json:"ciHighPct"`
	RelativeCILowPct    float64 `json:"relativeCiLowPct"`
	RelativeCIHighPct   float64 `json:"relativeCiHighPct"`
	CILower             float64 `json:"ciLower"`
	CIUpper             float64 `json:"ciUpper"`
	ObservedPower       float64 `json:"observedPower"`
	ConfidenceLevel     float64 `json:"confidenceLevel"`
	Significant         bool    `json:"significant"`
	SampleRatioMismatch bool    `json:"sampleRatioMismatch"`
	SRMPValue           float64 `json:"srmPValue"`
}

// SampleSizeEstimate summarizes power and MDE sample-size requirements.
type SampleSizeEstimate struct {
	BaselineRate       float64 `json:"baselineRate"`
	BaselineRatePct    float64 `json:"baselineRatePct"`
	TargetRate         float64 `json:"targetRate"`
	TargetRatePct      float64 `json:"targetRatePct"`
	MDERelativePct     float64 `json:"mdeRelativePct"`
	MDEAbsolutePct     float64 `json:"mdeAbsolutePct"`
	ConfidenceLevel    float64 `json:"confidenceLevel"`
	Alpha              float64 `json:"alpha"`
	Power              float64 `json:"power"`
	NumVariants        int     `json:"numVariants"`
	AllocationPct      int     `json:"allocationPct"`
	DailyTraffic       int     `json:"dailyTraffic,omitempty"`
	RequiredPerVariant int64   `json:"requiredPerVariant"`
	TotalRequired      int64   `json:"totalRequired"`
	EstimatedDays      int     `json:"estimatedDays,omitempty"`
}

// ComputeVariantStats runs a pooled two-sided two-proportion z-test and builds
// an unpooled Wald confidence interval for (treatRate - controlRate).
// Rates in ControlRate/TreatRate are in [0, 1]; *Pct fields are in [0, 100]
// (or relative percentage points for lift) so callers never double-multiply by 100.
func ComputeVariantStats(controlExposures, controlConversions, treatExposures, treatConversions int64, confidenceLevel float64) VariantComparison {
	if confidenceLevel <= 0 || confidenceLevel >= 1 || math.IsNaN(confidenceLevel) {
		confidenceLevel = DefaultConfidenceLevel
	}
	out := VariantComparison{
		ControlExposures:   controlExposures,
		ControlConversions: controlConversions,
		TreatExposures:     treatExposures,
		TreatConversions:   treatConversions,
		ConfidenceLevel:    confidenceLevel,
		PValue:             1,
		SRMPValue:          1,
	}
	if controlExposures <= 0 || treatExposures <= 0 {
		return out
	}

	pC := clampRate(float64(controlConversions) / float64(controlExposures))
	pT := clampRate(float64(treatConversions) / float64(treatExposures))
	nC := float64(controlExposures)
	nT := float64(treatExposures)

	diff := pT - pC
	out.ControlRate = pC
	out.TreatRate = pT
	out.ControlRatePct = pC * 100
	out.TreatRatePct = pT * 100
	out.AbsoluteLift = diff
	out.AbsoluteLiftPct = diff * 100

	if pC > 0 {
		out.RelativeLiftPct = (diff / pC) * 100
	}

	// Pooled two-proportion z-test.
	pPool := clampRate(float64(controlConversions+treatConversions) / (nC + nT))
	sePool := math.Sqrt(pPool * (1 - pPool) * (1/nC + 1/nT))
	if sePool > 0 {
		z := diff / sePool
		out.ZScore = z
		out.PValue = math.Erfc(math.Abs(z) / math.Sqrt2)
	} else {
		out.ZScore = 0
		out.PValue = 1
	}

	// Unpooled Wald confidence interval for the difference of proportions.
	alpha := 1 - confidenceLevel
	zCrit := normalQuantile(1 - alpha/2)
	seUnpooled := math.Sqrt((pC*(1-pC))/nC + (pT*(1-pT))/nT)
	ciLow := diff - zCrit*seUnpooled
	ciHigh := diff + zCrit*seUnpooled
	out.CILow = ciLow
	out.CIHigh = ciHigh
	out.CILowPct = ciLow * 100
	out.CIHighPct = ciHigh * 100
	if pC > 0 {
		out.RelativeCILowPct = (ciLow / pC) * 100
		out.RelativeCIHighPct = (ciHigh / pC) * 100
		out.CILower = out.RelativeCILowPct
		out.CIUpper = out.RelativeCIHighPct
	} else {
		out.CILower = out.CILowPct
		out.CIUpper = out.CIHighPct
	}

	out.ObservedPower = ComputeObservedPower(controlExposures, treatExposures, pC, pT, alpha)
	out.Significant = out.PValue < alpha

	// Pairwise 50/50 SRM check when called standalone; experiment-level CheckSRM
	// overrides this with exact configured variant weights.
	srm, _, srmP := CheckSRM([]int64{controlExposures, treatExposures}, []int{1, 1})
	out.SampleRatioMismatch = srm
	out.SRMPValue = srmP

	return out
}

// ComputeObservedPower calculates the achieved two-sided statistical power (0..1)
// for a two-proportion test given sample sizes, observed conversion rates, and alpha.
func ComputeObservedPower(nControl, nTreat int64, pControl, pTreat, alpha float64) float64 {
	if nControl <= 0 || nTreat <= 0 {
		return 0
	}
	if alpha <= 0 || alpha >= 1 || math.IsNaN(alpha) {
		alpha = 1 - DefaultConfidenceLevel
	}
	pC := clampRate(pControl)
	pT := clampRate(pTreat)
	diff := math.Abs(pT - pC)
	if diff == 0 {
		return alpha
	}
	nC := float64(nControl)
	nT := float64(nTreat)
	pPool := clampRate((pC*nC + pT*nT) / (nC + nT))
	seNull := math.Sqrt(pPool * (1 - pPool) * (1/nC + 1/nT))
	seAlt := math.Sqrt((pC*(1-pC))/nC + (pT*(1-pT))/nT)
	if seAlt <= 0 {
		if diff > 0 {
			return 1
		}
		return alpha
	}
	zCrit := normalQuantile(1 - alpha/2)
	power := normalCDF((diff-zCrit*seNull)/seAlt) + normalCDF((-diff-zCrit*seNull)/seAlt)
	return clampRate(power)
}

// ComputeSampleSize calculates per-variant and total required exposures to detect
// mdeRelativePct (relative lift %, e.g. 10 for +10% relative) from baselineRate
// (in (0,1), or >1 interpreted as percent) at confidenceLevel and statistical power.
func ComputeSampleSize(baselineRate, mdeRelativePct, confidenceLevel, power float64, numVariants, dailyTraffic, allocationPct int) SampleSizeEstimate {
	if baselineRate > 1 && baselineRate <= 100 {
		baselineRate = baselineRate / 100
	}
	if baselineRate <= 0 || math.IsNaN(baselineRate) || math.IsInf(baselineRate, 0) {
		baselineRate = 0.10
	}
	if baselineRate >= 0.9999 {
		baselineRate = 0.9999
	}
	if mdeRelativePct <= 0 || math.IsNaN(mdeRelativePct) || math.IsInf(mdeRelativePct, 0) {
		mdeRelativePct = 10
	}
	confidenceLevel = EffectiveConfidence(confidenceLevel)
	if power <= 0.5 || power >= 0.9999 || math.IsNaN(power) {
		power = 0.80
	}
	if numVariants < 2 {
		numVariants = 2
	}
	allocationPct = EffectiveAllocation(allocationPct)

	alpha := 1 - confidenceLevel
	p1 := baselineRate
	p2 := p1 * (1 + mdeRelativePct/100)
	if p2 >= 0.9999 {
		p2 = 0.9999
	}
	diff := math.Abs(p2 - p1)
	if diff < 1e-9 {
		diff = 1e-4
	}

	zAlpha := normalQuantile(1 - alpha/2)
	zBeta := normalQuantile(power)
	pBar := (p1 + p2) / 2
	num := zAlpha*math.Sqrt(2*pBar*(1-pBar)) + zBeta*math.Sqrt(p1*(1-p1)+p2*(1-p2))
	perArm := int64(math.Ceil((num * num) / (diff * diff)))
	if perArm < 1 {
		perArm = 1
	}
	totalReq := perArm * int64(numVariants)

	est := SampleSizeEstimate{
		BaselineRate:       p1,
		BaselineRatePct:    p1 * 100,
		TargetRate:         p2,
		TargetRatePct:      p2 * 100,
		MDERelativePct:     mdeRelativePct,
		MDEAbsolutePct:     (p2 - p1) * 100,
		ConfidenceLevel:    confidenceLevel,
		Alpha:              alpha,
		Power:              power,
		NumVariants:        numVariants,
		AllocationPct:      allocationPct,
		DailyTraffic:       dailyTraffic,
		RequiredPerVariant: perArm,
		TotalRequired:      totalReq,
	}
	if dailyTraffic > 0 {
		eligibleDaily := float64(dailyTraffic) * (float64(allocationPct) / 100)
		if eligibleDaily > 0 {
			est.EstimatedDays = int(math.Ceil(float64(totalReq) / eligibleDaily))
		}
	}
	return est
}

// MetricOutcome classifies a variant comparison as win, regression, or neutral
// taking the metric's optimization direction into account.
func MetricOutcome(relativeLiftPct float64, significant bool, direction string) string {
	if !significant {
		return "neutral"
	}
	if direction == experimentsv1alpha1.DirectionLowerIsBetter {
		if relativeLiftPct < 0 {
			return "win"
		}
		if relativeLiftPct > 0 {
			return "regression"
		}
		return "neutral"
	}
	if relativeLiftPct > 0 {
		return "win"
	}
	if relativeLiftPct < 0 {
		return "regression"
	}
	return "neutral"
}

func normalCDF(z float64) float64 {
	return 0.5 * math.Erfc(-z/math.Sqrt2)
}

// CheckSRM performs a Pearson chi-squared goodness-of-fit test comparing
// observed exposures against configured variant weights. It flags a Sample Ratio
// Mismatch when total sample >= DefaultSRMMinSample and p-value < DefaultSRMPThreshold.
func CheckSRM(observed []int64, expectedWeights []int) (mismatch bool, chiSq float64, pValue float64) {
	if len(observed) < 2 || len(observed) != len(expectedWeights) {
		return false, 0, 1
	}
	var totalObs int64
	var totalWeight float64
	for i := range observed {
		if observed[i] < 0 || expectedWeights[i] <= 0 {
			return false, 0, 1
		}
		totalObs += observed[i]
		totalWeight += float64(expectedWeights[i])
	}
	if totalObs == 0 || totalWeight <= 0 {
		return false, 0, 1
	}

	for i := range observed {
		expected := float64(totalObs) * (float64(expectedWeights[i]) / totalWeight)
		if expected <= 0 {
			continue
		}
		delta := float64(observed[i]) - expected
		chiSq += (delta * delta) / expected
	}

	df := float64(len(observed) - 1)
	pValue = chiSquaredSurvival(chiSq, df)
	mismatch = totalObs >= DefaultSRMMinSample && pValue < DefaultSRMPThreshold
	return mismatch, chiSq, pValue
}

// FormatLiftPct formats a relative lift percentage (already in percentage points, e.g. 14.23 -> "+14.2%").
func FormatLiftPct(liftPct float64) string {
	if math.IsNaN(liftPct) || math.IsInf(liftPct, 0) {
		return "0.0%"
	}
	if liftPct > 0 {
		return fmt.Sprintf("+%.1f%%", liftPct)
	}
	return fmt.Sprintf("%.1f%%", liftPct)
}

// FormatPValue formats a p-value concisely for tables and status summaries.
func FormatPValue(p float64) string {
	if math.IsNaN(p) || math.IsInf(p, 0) {
		return "1.0000"
	}
	if p < 0.0001 {
		return "<0.0001"
	}
	return fmt.Sprintf("%.4f", p)
}

// ValidateTransition enforces the experiment lifecycle state machine:
// draft -> running -> paused -> running -> concluded (and paused -> concluded).
func ValidateTransition(from, to string) error {
	if from == "" {
		from = experimentsv1alpha1.StateDraft
	}
	switch from {
	case experimentsv1alpha1.StateDraft:
		if to == experimentsv1alpha1.StateRunning {
			return nil
		}
	case experimentsv1alpha1.StateRunning:
		if to == experimentsv1alpha1.StatePaused || to == experimentsv1alpha1.StateConcluded {
			return nil
		}
	case experimentsv1alpha1.StatePaused:
		if to == experimentsv1alpha1.StateRunning || to == experimentsv1alpha1.StateConcluded {
			return nil
		}
	case experimentsv1alpha1.StateConcluded:
		return errors.New("concluded experiments cannot transition to another state")
	default:
		return fmt.Errorf("unknown experiment state %q", from)
	}
	return fmt.Errorf("invalid transition from %q to %q", from, to)
}

// ValidateVariants ensures an experiment has at least two unique, positive-weight
// variants and exactly one control variant.
func ValidateVariants(variants []experimentsv1alpha1.VariantSpec) error {
	if len(variants) < 2 {
		return errors.New("an experiment requires at least 2 variants")
	}
	seen := make(map[string]struct{}, len(variants))
	controls := 0
	for _, v := range variants {
		key := strings.TrimSpace(v.Key)
		if key == "" {
			return errors.New("variant key must not be empty")
		}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("duplicate variant key %q", key)
		}
		seen[key] = struct{}{}
		if strings.TrimSpace(v.Name) == "" {
			return fmt.Errorf("variant %q name must not be empty", key)
		}
		if v.Weight <= 0 {
			return fmt.Errorf("variant %q weight must be positive", key)
		}
		if v.IsControl {
			controls++
		}
	}
	if controls != 1 {
		return fmt.Errorf("an experiment must designate exactly 1 control variant (found %d)", controls)
	}
	return nil
}

// FindControl returns the control variant from a slice (or the first variant if none marked).
func FindControl(variants []experimentsv1alpha1.VariantSpec) (experimentsv1alpha1.VariantSpec, bool) {
	for _, v := range variants {
		if v.IsControl {
			return v, true
		}
	}
	if len(variants) > 0 {
		return variants[0], false
	}
	return experimentsv1alpha1.VariantSpec{}, false
}

// EffectiveState normalizes an empty experiment state to draft.
func EffectiveState(state string) string {
	if state == "" {
		return experimentsv1alpha1.StateDraft
	}
	return state
}

// EffectiveAllocation normalizes an unset traffic allocation percentage to 100.
func EffectiveAllocation(pct int) int {
	if pct <= 0 {
		return 100
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// EffectiveConfidence normalizes an unset or invalid confidence level to 0.95.
func EffectiveConfidence(level float64) float64 {
	if level <= 0 || level >= 1 || math.IsNaN(level) {
		return DefaultConfidenceLevel
	}
	return level
}

func clampRate(r float64) float64 {
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

// normalQuantile computes the inverse standard normal CDF (probit) using
// Peter J. Acklam's rational approximation (max relative error ~1.15e-9).
func normalQuantile(p float64) float64 {
	if p <= 0 {
		return math.Inf(-1)
	}
	if p >= 1 {
		return math.Inf(1)
	}
	if p == 0.5 {
		return 0
	}

	const (
		a1 = -3.969683028665376e+01
		a2 = 2.209460984245205e+02
		a3 = -2.759285104469687e+02
		a4 = 1.383577518672690e+02
		a5 = -3.066479806614716e+01
		a6 = 2.506628277459239e+00

		b1 = -5.447609879822406e+01
		b2 = 1.615858368580409e+02
		b3 = -1.556989798598866e+02
		b4 = 6.680131188771972e+01
		b5 = -1.328068155288572e+01

		c1 = -7.784894002430293e-03
		c2 = -3.223964580411365e-01
		c3 = -2.400758277161838e+00
		c4 = -2.549732539343734e+00
		c5 = 4.374664141464968e+00
		c6 = 2.938163982698783e+00

		d1 = 7.784695709041462e-03
		d2 = 3.224671290700398e-01
		d3 = 2.445134137142996e+00
		d4 = 3.754408661907416e+00

		pLow  = 0.02425
		pHigh = 1 - pLow
	)

	if p < pLow {
		q := math.Sqrt(-2 * math.Log(p))
		return (((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) / ((((d1*q+d2)*q+d3)*q+d4)*q + 1)
	}
	if p <= pHigh {
		q := p - 0.5
		r := q * q
		return (((((a1*r+a2)*r+a3)*r+a4)*r+a5)*r + a6) * q / (((((b1*r+b2)*r+b3)*r+b4)*r+b5)*r + 1)
	}
	q := math.Sqrt(-2 * math.Log(1-p))
	return -(((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) / ((((d1*q+d2)*q+d3)*q+d4)*q + 1)
}

// chiSquaredSurvival returns P(X >= x) for X ~ chi-squared(df), equal to the
// regularized upper incomplete gamma function Q(df/2, x/2).
func chiSquaredSurvival(x, df float64) float64 {
	if x <= 0 {
		return 1
	}
	if df <= 0 {
		return 0
	}
	return upperGammaQ(df/2, x/2)
}

// upperGammaQ computes Q(a, x) = 1 - P(a, x) using series expansion for x < a+1
// and Lentz's continued fraction for x >= a+1 (Numerical Recipes standard).
func upperGammaQ(a, x float64) float64 {
	const (
		maxIter = 200
		eps     = 1e-14
		fpMin   = 1e-300
	)
	lg, _ := math.Lgamma(a)
	if x < a+1 {
		// Lower regularized gamma P(a, x) via power series.
		ap := a
		sum := 1.0 / a
		del := sum
		for n := 0; n < maxIter; n++ {
			ap++
			del *= x / ap
			sum += del
			if math.Abs(del) < math.Abs(sum)*eps {
				break
			}
		}
		p := sum * math.Exp(-x+a*math.Log(x)-lg)
		if p > 1 {
			p = 1
		}
		return 1 - p
	}
	// Upper regularized gamma Q(a, x) via continued fraction.
	b := x + 1 - a
	c := 1.0 / fpMin
	d := 1.0 / b
	h := d
	for i := 1; i <= maxIter; i++ {
		an := -float64(i) * (float64(i) - a)
		b += 2
		d = an*d + b
		if math.Abs(d) < fpMin {
			d = fpMin
		}
		c = b + an/c
		if math.Abs(c) < fpMin {
			c = fpMin
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < eps {
			break
		}
	}
	q := math.Exp(-x+a*math.Log(x)-lg) * h
	if q < 0 {
		return 0
	}
	if q > 1 {
		return 1
	}
	return q
}
