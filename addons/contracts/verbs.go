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

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	contractsv1alpha1 "github.com/railgrid/addon-samples/addons/contracts/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/contracts/contracts"
)

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{Resource: "agreements", Name: "send", Handle: handleSend(db)},
		{Resource: "agreements", Name: "sign", Handle: handleSign(db)},
		{Resource: "agreements", Name: "void", Handle: handleVoid(db)},
		{Resource: "agreements", Name: "renew", Handle: handleRenew(db)},
		{Resource: "agreements", Name: "verify-chain", Handle: handleVerifyChain(db)},
		{Resource: "agreements", Name: "publish-redline-doc", Handle: handlePublishRedlineDoc(db)},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("only POST is served, got %s", r.Method))
	return false
}

func callerName(call addon.Call) string {
	if call.Caller != nil && call.Caller.GetName() != "" {
		return call.Caller.GetName()
	}
	return "unknown"
}

func requireAgreementVerb(ctx context.Context, call addon.Call, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    agreementsGVR.Group,
		Version:  agreementsGVR.Version,
		Resource: agreementsGVR.Resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed: %w", err)
	}
	if !allowed {
		if name != "" {
			return fmt.Errorf("you may not %s agreement %q in this workspace", verb, name)
		}
		return fmt.Errorf("you may not %s agreements in this workspace", verb)
	}
	return nil
}

func loadAgreement(ctx context.Context, call addon.Call, name string) (*contractsv1alpha1.Agreement, error) {
	if call.Workspace == nil {
		return nil, &httpActionError{Status: http.StatusBadGateway, Code: "WorkspaceUnavailable", Message: "workspace client is not configured"}
	}
	u, err := call.Workspace.Resource(agreementsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var ag contractsv1alpha1.Agreement
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &ag); err != nil {
		return nil, err
	}
	return &ag, nil
}

func kubeErrorStatus(err error, fallbackStatus int, fallbackCode string) (int, string) {
	switch {
	case apierrors.IsNotFound(err):
		return http.StatusNotFound, "NotFound"
	case apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
		return http.StatusForbidden, "Forbidden"
	case apierrors.IsInvalid(err) || apierrors.IsBadRequest(err):
		return http.StatusBadRequest, "InvalidRequest"
	case apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err):
		return http.StatusConflict, "Conflict"
	default:
		return fallbackStatus, fallbackCode
	}
}

func saveAgreement(ctx context.Context, call addon.Call, ag *contractsv1alpha1.Agreement) (*contractsv1alpha1.Agreement, error) {
	obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ag)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: obj}
	updated, err := call.Workspace.Resource(agreementsGVR).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out contractsv1alpha1.Agreement
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func saveAgreementStatus(ctx context.Context, call addon.Call, ag *contractsv1alpha1.Agreement) error {
	obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ag)
	if err != nil {
		return err
	}
	u := &unstructured.Unstructured{Object: obj}
	_, err = call.Workspace.Resource(agreementsGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}

func applyChainAndRenewalStatus(ag *contractsv1alpha1.Agreement, chain contracts.ChainVerificationResult, now time.Time) {
	risk, days, hasExpiry := contracts.RenewalRisk(ag.Spec.State, ag.Spec.ExpiresAt, now)
	ag.Status.SignerCount = int32(len(ag.Spec.Signers))
	ag.Status.SignedCount = int32(chain.Count)
	ag.Status.ChainValid = chain.Valid
	ag.Status.ChainHeadHash = chain.HeadHash
	if hasExpiry {
		ag.Status.DaysUntilExpiry = int32(days)
	} else {
		ag.Status.DaysUntilExpiry = 0
	}
	ag.Status.RenewalRisk = risk
	ag.Status.ObservedGeneration = ag.Generation
}

func sendAgreementAction(ctx context.Context, db *database.DB, call addon.Call, name, note string) (map[string]any, int, string, error) {
	ag, err := loadAgreement(ctx, call, name)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "LoadFailed")
		return nil, st, code, err
	}
	if !contracts.CanSend(ag.Spec.State) {
		return nil, http.StatusConflict, "InvalidState", fmt.Errorf("cannot send agreement in state %q (must be draft)", contracts.EffectiveState(ag.Spec.State))
	}
	docHash := contracts.ComputeDocumentHash(ag.Spec.Title, ag.Spec.Counterparty, ag.Spec.BodyMarkdown)
	ag.Spec.DocumentSHA256 = docHash
	ag.Spec.State = contractsv1alpha1.StateSent
	updated, err := saveAgreement(ctx, call, ag)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "UpdateFailed")
		return nil, st, code, err
	}
	detail := fmt.Sprintf("Sent for signature; document SHA-256 frozen (%s).", shortSHA(docHash))
	if strings.TrimSpace(note) != "" {
		detail = detail + " " + strings.TrimSpace(note)
	}
	ws := db.Workspace(call.Cluster)
	_, _ = contracts.AppendEvent(ctx, ws, contracts.AppendEventInput{
		AgreementUID:  string(updated.UID),
		AgreementName: updated.Name,
		Actor:         callerName(call),
		EventType:     "sent",
		Detail:        detail,
	})
	return map[string]any{
		"name":           updated.Name,
		"state":          updated.Spec.State,
		"documentSHA256": docHash,
	}, http.StatusOK, "", nil
}

type signInput struct {
	SignerName    string `json:"signerName"`
	SignerEmail   string `json:"signerEmail"`
	SignerRole    string `json:"signerRole"`
	SignatureText string `json:"signatureText"`
	IPHint        string `json:"ipHint"`
}

func signAgreementAction(ctx context.Context, db *database.DB, call addon.Call, name string, in signInput) (map[string]any, int, string, error) {
	ag, err := loadAgreement(ctx, call, name)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "LoadFailed")
		return nil, st, code, err
	}
	if !contracts.CanSign(ag.Spec.State) {
		return nil, http.StatusConflict, "InvalidState", fmt.Errorf("cannot sign agreement in state %q (must be sent or partially_signed)", contracts.EffectiveState(ag.Spec.State))
	}
	email := contracts.NormalizeEmail(in.SignerEmail)
	if email == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("signerEmail is required")
	}
	if strings.TrimSpace(in.SignatureText) == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("signatureText is required")
	}

	var matched *contractsv1alpha1.SignerSpec
	for i := range ag.Spec.Signers {
		if contracts.NormalizeEmail(ag.Spec.Signers[i].Email) == email {
			matched = &ag.Spec.Signers[i]
			break
		}
	}
	if matched == nil {
		return nil, http.StatusBadRequest, "UnauthorizedSigner", fmt.Errorf("email %q is not listed on this agreement's signers", email)
	}

	signerName := strings.TrimSpace(in.SignerName)
	if signerName == "" {
		signerName = matched.Name
	}
	signerRole := strings.TrimSpace(in.SignerRole)
	if signerRole == "" {
		signerRole = matched.Role
	}

	docHash := ag.Spec.DocumentSHA256
	if docHash == "" {
		docHash = contracts.ComputeDocumentHash(ag.Spec.Title, ag.Spec.Counterparty, ag.Spec.BodyMarkdown)
		ag.Spec.DocumentSHA256 = docHash
	}

	ws := db.Workspace(call.Cluster)
	sig, err := contracts.AppendSignature(ctx, ws, contracts.AppendSignatureInput{
		AgreementUID:   string(ag.UID),
		AgreementName:  ag.Name,
		SignerName:     signerName,
		SignerEmail:    email,
		SignerRole:     signerRole,
		IPHint:         strings.TrimSpace(in.IPHint),
		SignatureText:  strings.TrimSpace(in.SignatureText),
		DocumentSHA256: docHash,
	})
	if err != nil {
		if errors.Is(err, contracts.ErrAlreadySigned) {
			return nil, http.StatusConflict, "AlreadySigned", err
		}
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}

	sigs, err := contracts.ListSignatures(ctx, ws, string(ag.UID))
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	chain := contracts.VerifySignatureChain(sigs)
	nextState := contractsv1alpha1.StatePartiallySigned
	if len(ag.Spec.Signers) > 0 && len(sigs) >= len(ag.Spec.Signers) {
		nextState = contractsv1alpha1.StateSigned
	}
	ag.Spec.State = nextState
	updated, err := saveAgreement(ctx, call, ag)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "UpdateFailed")
		return nil, st, code, err
	}
	applyChainAndRenewalStatus(updated, chain, time.Now().UTC())
	_ = saveAgreementStatus(ctx, call, updated)

	_, _ = contracts.AppendEvent(ctx, ws, contracts.AppendEventInput{
		AgreementUID:  string(updated.UID),
		AgreementName: updated.Name,
		Actor:         fmt.Sprintf("%s (%s)", signerName, email),
		EventType:     "signed",
		Detail:        fmt.Sprintf("Signed as %s; chain head %s (%d/%d).", signerRole, shortSHA(sig.EntryHash), len(sigs), len(updated.Spec.Signers)),
	})

	return map[string]any{
		"signature":   sig,
		"state":       updated.Spec.State,
		"signedCount": len(sigs),
		"signerCount": len(updated.Spec.Signers),
		"chain":       chain,
	}, http.StatusOK, "", nil
}

func voidAgreementAction(ctx context.Context, db *database.DB, call addon.Call, name, reason string) (map[string]any, int, string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, http.StatusBadRequest, "BadInput", errors.New("reason is required to void an agreement")
	}
	ag, err := loadAgreement(ctx, call, name)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "LoadFailed")
		return nil, st, code, err
	}
	if !contracts.CanVoid(ag.Spec.State) {
		return nil, http.StatusConflict, "InvalidState", errors.New("agreement is already voided")
	}
	ag.Spec.State = contractsv1alpha1.StateVoided
	updated, err := saveAgreement(ctx, call, ag)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "UpdateFailed")
		return nil, st, code, err
	}
	ws := db.Workspace(call.Cluster)
	sigs, _ := contracts.ListSignatures(ctx, ws, string(updated.UID))
	applyChainAndRenewalStatus(updated, contracts.VerifySignatureChain(sigs), time.Now().UTC())
	_ = saveAgreementStatus(ctx, call, updated)

	_, _ = contracts.AppendEvent(ctx, ws, contracts.AppendEventInput{
		AgreementUID:  string(updated.UID),
		AgreementName: updated.Name,
		Actor:         callerName(call),
		EventType:     "voided",
		Detail:        "Voided: " + reason,
	})
	return map[string]any{
		"name":   updated.Name,
		"state":  updated.Spec.State,
		"reason": reason,
	}, http.StatusOK, "", nil
}

type renewInput struct {
	TermMonths        int  `json:"termMonths"`
	RenewalNoticeDays *int `json:"renewalNoticeDays"`
}

func renewAgreementAction(ctx context.Context, db *database.DB, call addon.Call, name string, in renewInput) (map[string]any, int, string, error) {
	ag, err := loadAgreement(ctx, call, name)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "LoadFailed")
		return nil, st, code, err
	}
	if !contracts.CanRenew(ag.Spec.State) {
		return nil, http.StatusConflict, "InvalidState", fmt.Errorf("cannot renew agreement in state %q (must be signed or expired)", contracts.EffectiveState(ag.Spec.State))
	}
	term := in.TermMonths
	if term <= 0 {
		term = 12
	}
	if term > 120 {
		return nil, http.StatusBadRequest, "BadInput", errors.New("termMonths must be between 1 and 120")
	}
	newExpiry := contracts.ExtendExpiry(ag.Spec.ExpiresAt, term, time.Now().UTC())
	ag.Spec.ExpiresAt = newExpiry
	if ag.Spec.State == contractsv1alpha1.StateExpired {
		ag.Spec.State = contractsv1alpha1.StateSigned
	}
	if in.RenewalNoticeDays != nil {
		if *in.RenewalNoticeDays < 0 || *in.RenewalNoticeDays > 365 {
			return nil, http.StatusBadRequest, "BadInput", errors.New("renewalNoticeDays must be between 0 and 365")
		}
		ag.Spec.RenewalNoticeDays = int32(*in.RenewalNoticeDays)
	}
	updated, err := saveAgreement(ctx, call, ag)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "UpdateFailed")
		return nil, st, code, err
	}
	ws := db.Workspace(call.Cluster)
	sigs, _ := contracts.ListSignatures(ctx, ws, string(updated.UID))
	applyChainAndRenewalStatus(updated, contracts.VerifySignatureChain(sigs), time.Now().UTC())
	_ = saveAgreementStatus(ctx, call, updated)

	_, _ = contracts.AppendEvent(ctx, ws, contracts.AppendEventInput{
		AgreementUID:  string(updated.UID),
		AgreementName: updated.Name,
		Actor:         callerName(call),
		EventType:     "renewed",
		Detail:        fmt.Sprintf("Renewed for %d months; new expiration %s.", term, newExpiry),
	})
	return map[string]any{
		"name":              updated.Name,
		"state":             updated.Spec.State,
		"expiresAt":         newExpiry,
		"renewalNoticeDays": updated.Spec.RenewalNoticeDays,
		"daysUntilExpiry":   updated.Status.DaysUntilExpiry,
		"renewalRisk":       updated.Status.RenewalRisk,
	}, http.StatusOK, "", nil
}

func verifyChainAction(ctx context.Context, db *database.DB, call addon.Call, name string) (contracts.ChainVerificationResult, int, string, error) {
	ag, err := loadAgreement(ctx, call, name)
	if err != nil {
		st, code := kubeErrorStatus(err, http.StatusBadGateway, "LoadFailed")
		return contracts.ChainVerificationResult{}, st, code, err
	}
	ws := db.Workspace(call.Cluster)
	sigs, err := contracts.ListSignatures(ctx, ws, string(ag.UID))
	if err != nil {
		return contracts.ChainVerificationResult{}, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	res := contracts.VerifySignatureChain(sigs)
	detail := fmt.Sprintf("Verified %d signatures; head %s.", res.Count, shortSHA(res.HeadHash))
	if !res.Valid {
		detail = fmt.Sprintf("Chain verification FAILED at index %d: %s", res.BrokenAtIndex, res.BrokenReason)
	}
	_, _ = contracts.AppendEvent(ctx, ws, contracts.AppendEventInput{
		AgreementUID:  string(ag.UID),
		AgreementName: ag.Name,
		Actor:         callerName(call),
		EventType:     "chain_verified",
		Detail:        detail,
	})
	applyChainAndRenewalStatus(ag, res, time.Now().UTC())
	_ = saveAgreementStatus(ctx, call, ag)
	return res, http.StatusOK, "", nil
}

func handleSend(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, call.Name, "update"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in struct {
			Note string `json:"note"`
		}
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, status, code, err := sendAgreementAction(r.Context(), db, call, call.Name, in.Note)
		if err != nil {
			addon.Fail(w, status, code, err.Error())
			return
		}
		addon.Result(w, res)
	}
}

func handleSign(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, call.Name, "update"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in signInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, status, code, err := signAgreementAction(r.Context(), db, call, call.Name, in)
		if err != nil {
			addon.Fail(w, status, code, err.Error())
			return
		}
		addon.Result(w, res)
	}
}

func handleVoid(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, call.Name, "update"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in struct {
			Reason string `json:"reason"`
		}
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, status, code, err := voidAgreementAction(r.Context(), db, call, call.Name, in.Reason)
		if err != nil {
			addon.Fail(w, status, code, err.Error())
			return
		}
		addon.Result(w, res)
	}
}

func handleRenew(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, call.Name, "update"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in renewInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, status, code, err := renewAgreementAction(r.Context(), db, call, call.Name, in)
		if err != nil {
			addon.Fail(w, status, code, err.Error())
			return
		}
		addon.Result(w, res)
	}
}

func handleVerifyChain(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, call.Name, "get"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var _discard json.RawMessage
		_ = addon.Input(r, &_discard)
		res, status, code, err := verifyChainAction(r.Context(), db, call, call.Name)
		if err != nil {
			addon.Fail(w, status, code, err.Error())
			return
		}
		addon.Result(w, res)
	}
}

func shortSHA(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12] + "…"
}
