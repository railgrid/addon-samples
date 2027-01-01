import { GROUP, VERSION, type VariantSpec } from '../addon'

export type SDKLanguage = 'typescript' | 'go' | 'curl'

export interface SDKSnippetInput {
  experimentName: string
  cluster?: string
  featureFlagKey?: string
  primaryMetricRef?: string
  variants?: readonly VariantSpec[]
}

function escapeJSString(raw: string): string {
  return JSON.stringify(raw)
}

function escapeGoString(raw: string): string {
  return JSON.stringify(raw)
}

function escapeShellSingle(raw: string): string {
  return `'${raw.replace(/'/g, `'\\''`)}'`
}

function normalizeVariants(variants?: readonly VariantSpec[]): Array<{ key: string; name: string; isControl: boolean }> {
  if (!variants?.length) {
    return [
      { key: 'control', name: 'Control', isControl: true },
      { key: 'treatment', name: 'Treatment', isControl: false },
    ]
  }
  return variants.map(v => ({
    key: (v.key || 'variant').trim() || 'variant',
    name: (v.name || v.key || 'Variant').trim(),
    isControl: Boolean(v.isControl),
  }))
}

/**
 * Generates copy-ready TypeScript, Go, and curl integration snippets pre-filled
 * with the experiment's exact name, feature flag key, variant branches, and
 * Railgrid assign / record-event API paths. Never hardcodes credentials.
 */
export function buildSDKSnippets(input: SDKSnippetInput): Record<SDKLanguage, string> {
  const expName = (input.experimentName || 'my-experiment').trim()
  const cluster = (input.cluster || '<workspace-cluster>').trim() || '<workspace-cluster>'
  const flagKey = (input.featureFlagKey || `ff_${expName.replace(/[^a-zA-Z0-9_]/g, '_')}`).trim()
  const metricRef = (input.primaryMetricRef || 'primary-conversion').trim()
  const variants = normalizeVariants(input.variants)
  const primaryTreatment = variants.find(v => !v.isControl) ?? variants[1] ?? variants[0]

  const apiBase = `/clusters/${encodeURIComponent(cluster)}/apis/${GROUP}/${VERSION}`
  const assignPath = `${apiBase}/assign`
  const recordEventPath = `${apiBase}/experiments/${encodeURIComponent(expName)}/record-event`

  // TypeScript (Railgrid ctx.fetch / bearer fetch — zero hardcoded secrets)
  const tsBranches = variants
    .map(v => {
      const comment = v.isControl ? `// Control baseline (${v.name})` : `// Treatment arm (${v.name})`
      return `    case ${escapeJSString(v.key)}:\n      ${comment}\n      return renderVariant(${escapeJSString(v.key)})`
    })
    .join('\n')

  const typescript = `// Feature flag: ${flagKey} | Experiment: ${expName}
// Uses the signed-in Railgrid context fetcher (ctx.fetch) — no hardcoded tokens.
const EXPERIMENT = ${escapeJSString(expName)}
const METRIC = ${escapeJSString(metricRef)}
const ASSIGN_URL = ${escapeJSString(assignPath)}
const RECORD_URL = ${escapeJSString(recordEventPath)}

export async function evaluate${flagKey.replace(/[^a-zA-Z0-9]+(.)/g, (_, c: string) => c.toUpperCase()).replace(/^[a-z]/, c => c.toUpperCase())}(
  fetchFn: typeof fetch,
  subjectId: string,
  segment = 'web',
) {
  const query = new URLSearchParams({ experiment: EXPERIMENT, subjectId })
  const assignRes = await fetchFn(\`\${ASSIGN_URL}?\${query.toString()}\`, {
    headers: { Accept: 'application/json' },
  })
  if (!assignRes.ok) throw new Error(\`assign failed: \${assignRes.status}\`)
  const { result } = await assignRes.json()

  if (!result?.inExperiment) return renderVariant(${escapeJSString(variants[0].key)})

  // Record deterministic exposure once the arm renders
  await fetchFn(RECORD_URL, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({
      input: {
        subjectId,
        variantKey: result.variantKey,
        eventType: 'exposure',
        segment,
      },
    }),
  })

  switch (result.variantKey) {
${tsBranches}
    default:
      return renderVariant(${escapeJSString(variants[0].key)})
  }
}

export async function trackConversion(fetchFn: typeof fetch, subjectId: string, variantKey: string, segment = 'web') {
  await fetchFn(RECORD_URL, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({
      input: {
        subjectId,
        variantKey,
        eventType: 'conversion',
        metricName: METRIC,
        segment,
        value: 1,
      },
    }),
  })
}`

  // Go (standard library net/http reading RAILGRID_API_BASE + RAILGRID_TOKEN from env)
  const goCases = variants
    .map(v => `	case ${escapeGoString(v.key)}:\n		// ${v.isControl ? 'Control baseline' : 'Treatment arm'}: ${v.name}`)
    .join('\n')

  const go = `// Feature flag: ${flagKey} | Experiment: ${expName}
// Requires RAILGRID_API_BASE and RAILGRID_TOKEN in environment (never hardcode secrets).
package experimentsclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
)

const (
	experimentName = ${escapeGoString(expName)}
	primaryMetric  = ${escapeGoString(metricRef)}
	assignPath     = ${escapeGoString(assignPath)}
	recordPath     = ${escapeGoString(recordEventPath)}
)

func AssignAndTrack(ctx context.Context, subjectID, segment string) (string, error) {
	baseURL := os.Getenv("RAILGRID_API_BASE")
	token := os.Getenv("RAILGRID_TOKEN")

	q := url.Values{"experiment": {experimentName}, "subjectId": {subjectID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+assignPath+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var env struct {
		Result struct {
			InExperiment bool   \`json:"inExperiment"\`
			VariantKey   string \`json:"variantKey"\`
		} \`json:"result"\`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return "", err
	}
	if !env.Result.InExperiment {
		return ${escapeGoString(variants[0].key)}, nil
	}

	// Record exposure (set eventType="conversion" + metricName=primaryMetric on goal completion)
	payload, _ := json.Marshal(map[string]any{
		"input": map[string]any{
			"subjectId":  subjectID,
			"variantKey": env.Result.VariantKey,
			"eventType":  "exposure",
			"metricName": primaryMetric,
			"segment":    segment,
		},
	})
	evReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+recordPath, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	evReq.Header.Set("Authorization", "Bearer "+token)
	evReq.Header.Set("Content-Type", "application/json")
	if evResp, err := http.DefaultClient.Do(evReq); err == nil {
		evResp.Body.Close()
	}

	switch env.Result.VariantKey {
${goCases}
	default:
		return "", fmt.Errorf("unexpected variant %q", env.Result.VariantKey)
	}
	return env.Result.VariantKey, nil
}`

  // curl (uses $RAILGRID_API_BASE and $RAILGRID_TOKEN env vars — zero hardcoded tokens)
  const exposurePayload = JSON.stringify({
    input: {
      subjectId: 'user-42',
      variantKey: primaryTreatment.key,
      eventType: 'exposure',
      segment: 'web',
    },
  })
  const conversionPayload = JSON.stringify({
    input: {
      subjectId: 'user-42',
      variantKey: primaryTreatment.key,
      eventType: 'conversion',
      metricName: metricRef,
      segment: 'web',
      value: 1,
    },
  })

  const curl = `# Feature flag: ${flagKey} | Experiment: ${expName}
# Export RAILGRID_API_BASE (e.g. https://console.railgrid.ai) and RAILGRID_TOKEN before running.

# 1. Resolve deterministic SHA-256 variant assignment
curl -sS -G "\${RAILGRID_API_BASE:?}${assignPath}" \\
  -H "Authorization: Bearer \${RAILGRID_TOKEN:?}" \\
  -H "Accept: application/json" \\
  --data-urlencode experiment=${escapeShellSingle(expName)} \\
  --data-urlencode subjectId='user-42'

# 2. Record exposure event
curl -sS -X POST "\${RAILGRID_API_BASE:?}${recordEventPath}" \\
  -H "Authorization: Bearer \${RAILGRID_TOKEN:?}" \\
  -H "Content-Type: application/json" \\
  -d ${escapeShellSingle(exposurePayload)}

# 3. Record conversion event for primary metric (${metricRef})
curl -sS -X POST "\${RAILGRID_API_BASE:?}${recordEventPath}" \\
  -H "Authorization: Bearer \${RAILGRID_TOKEN:?}" \\
  -H "Content-Type: application/json" \\
  -d ${escapeShellSingle(conversionPayload)}`

  return { typescript, go, curl }
}
