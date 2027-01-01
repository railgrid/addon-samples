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

// Package contracts implements tamper-evident SHA-256 signature chaining,
// agreement lifecycle guards, money/renewal helpers, and workspace-scoped
// PostgreSQL persistence for the contracts add-on.
package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// GenesisHash is the prev_hash anchor for the first signature on an agreement.
const GenesisHash = "GENESIS"

// ChainVerificationResult describes the outcome of verifying an agreement's
// SHA-256 tamper-evident signature chain.
type ChainVerificationResult struct {
	Valid         bool   `json:"valid"`
	BrokenAtIndex int    `json:"brokenAtIndex"`
	BrokenReason  string `json:"brokenReason,omitempty"`
	HeadHash      string `json:"headHash"`
	Count         int    `json:"count"`
}

// ComputeDocumentHash returns the canonical SHA-256 hex digest of a contract's
// title, counterparty, and Markdown body. Length-prefixed encoding prevents
// field-boundary collisions.
func ComputeDocumentHash(title, counterparty, bodyMarkdown string) string {
	h := sha256.New()
	writeField(h, "railgrid-contract-doc-v1")
	writeField(h, strings.TrimSpace(title))
	writeField(h, strings.TrimSpace(counterparty))
	writeField(h, strings.ReplaceAll(bodyMarkdown, "\r\n", "\n"))
	return hex.EncodeToString(h.Sum(nil))
}

// ComputeSignatureHash returns the SHA-256 hex digest linking prevHash to the
// canonical signature record fields.
func ComputeSignatureHash(prevHash, agreementUID, signerEmail, signerRole, docSHA256, signatureText, signedAtRFC3339 string) string {
	h := sha256.New()
	writeField(h, "railgrid-contract-sig-v1")
	writeField(h, prevHash)
	writeField(h, agreementUID)
	writeField(h, NormalizeEmail(signerEmail))
	writeField(h, signerRole)
	writeField(h, docSHA256)
	writeField(h, signatureText)
	writeField(h, signedAtRFC3339)
	return hex.EncodeToString(h.Sum(nil))
}

func writeField(w interface{ Write([]byte) (int, error) }, s string) {
	_, _ = w.Write([]byte(strconv.Itoa(len(s))))
	_, _ = w.Write([]byte{':'})
	_, _ = w.Write([]byte(s))
	_, _ = w.Write([]byte{'\n'})
}

// NormalizeEmail trims whitespace and lowercases an email address.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// VerifySignatureChain verifies genesis anchoring, contiguous prevHash links,
// and exact SHA-256 entryHash recomputation for an ordered slice of signatures.
func VerifySignatureChain(sigs []Signature) ChainVerificationResult {
	res := ChainVerificationResult{
		Valid:         true,
		BrokenAtIndex: -1,
		HeadHash:      GenesisHash,
		Count:         len(sigs),
	}
	expectedPrev := GenesisHash
	for i, sig := range sigs {
		if sig.PrevHash != expectedPrev {
			return ChainVerificationResult{
				Valid:         false,
				BrokenAtIndex: i,
				BrokenReason:  fmt.Sprintf("signature %d prevHash mismatch: expected %s, got %s", i, shortHash(expectedPrev), shortHash(sig.PrevHash)),
				HeadHash:      res.HeadHash,
				Count:         len(sigs),
			}
		}
		signedAt := sig.SignedAt.UTC().Format(time.RFC3339)
		computed := ComputeSignatureHash(
			sig.PrevHash,
			sig.AgreementUID,
			sig.SignerEmail,
			sig.SignerRole,
			sig.DocumentSHA256,
			sig.SignatureText,
			signedAt,
		)
		if sig.EntryHash != computed {
			return ChainVerificationResult{
				Valid:         false,
				BrokenAtIndex: i,
				BrokenReason:  fmt.Sprintf("signature %d entryHash tampered: stored %s does not match computed %s", i, shortHash(sig.EntryHash), shortHash(computed)),
				HeadHash:      res.HeadHash,
				Count:         len(sigs),
			}
		}
		expectedPrev = sig.EntryHash
		res.HeadHash = sig.EntryHash
	}
	return res
}

func shortHash(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12] + "..."
}
