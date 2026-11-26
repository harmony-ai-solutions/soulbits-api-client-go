package soulbits

// Avatar REMOVAL tests — DELETE /v1/auth/me/avatar.
//
// The operation is generated from the canonical spec (pkg/openapi/openapi.yaml,
// byte-copied into this repo before `oapi-codegen v2.8.0` ran), so `go build`
// already proves the METHOD EXISTS and its types compile. These tests assert
// only what a generator cannot:
//
//   * it is a DELETE on the SAME path as the upload (not a POST to a
//     /delete-suffix), and it carries NO body and NO target id — that absence
//     is the user-scoping, not a validation;
//   * a second removal is an idempotent 204, never a 404 or a 500;
//   * the auth-service 403/503 envelopes carry the code in `error` (NOT the
//     social plane's `errCode`), so a caller branching on the wrong field
//     silently loses the ban-freeze and retryable branches;
//   * a 503 leaves the avatar SET — the purge runs before the column clear, so
//     a caller must not render "removed" after one.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

// TestDeleteAvatarIsDeleteOnTheUploadPathWithNoInput pins the shape of the
// request: DELETE, same path as the upload, no body, no id segment.
func TestDeleteAvatarIsDeleteOnTheUploadPathWithNoInput(t *testing.T) {
	t.Parallel()

	var (
		gotMethod string
		gotPath   string
		gotBody   string
		gotAuth   string
	)

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusNoContent)
	})

	if err := c.DeleteAvatar(context.Background()); err != nil {
		t.Fatalf("DeleteAvatar: %v", err)
	}

	if gotMethod != http.MethodDelete {
		t.Errorf("method = %q, want DELETE", gotMethod)
	}
	// The SAME path as the upload — removal is its own VERB, not a sub-resource.
	if gotPath != "/v1/auth/me/avatar" {
		t.Errorf("path = %q, want /v1/auth/me/avatar", gotPath)
	}
	// No body: there is no input a caller could point at another account.
	if gotBody != "" {
		t.Errorf("body = %q, want empty", gotBody)
	}
	if gotAuth != "Bearer sb_cloud_test" {
		t.Errorf("Authorization = %q, want the injected credential", gotAuth)
	}
}

// TestDeleteAvatarIsIdempotent pins that removing when nothing is set is
// SUCCESS. A retried or double-fired removal must never surface as a failure.
func TestDeleteAvatarIsIdempotent(t *testing.T) {
	t.Parallel()

	calls := 0
	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	})

	for i := 0; i < 2; i++ {
		if err := c.DeleteAvatar(context.Background()); err != nil {
			t.Fatalf("DeleteAvatar attempt %d: %v", i+1, err)
		}
	}
	if calls != 2 {
		t.Errorf("server calls = %d, want 2", calls)
	}
}

// TestDeleteAvatarBanFreezeUsesTheErrorFieldNotErrCode pins the envelope SHAPE
// of the auth-service 403. The freeze body is the auth-service's
// `{error:<code>,message:<text>}` (plus the reasonCode/tier/until overlay), NOT
// the social plane's `errCode`. A client that assumes `errCode` on every
// endpoint loses exactly this branch.
func TestDeleteAvatarBanFreezeUsesTheErrorFieldNotErrCode(t *testing.T) {
	t.Parallel()

	const body = `{"error":"social_banned","message":"your profile is paused","reasonCode":"harassment","tier":"permanent","until":null}`

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(body))
	})

	err := c.DeleteAvatar(context.Background())
	if err == nil {
		t.Fatal("expected an error for a banned caller, got nil — a frozen removal must not look successful")
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *APIError", err)
	}
	if apiErr.StatusCode != http.StatusForbidden {
		t.Errorf("StatusCode = %d, want 403", apiErr.StatusCode)
	}
	// The branch value comes from `error`, because that is what the auth service
	// emits on this endpoint.
	if apiErr.Code != "social_banned" {
		t.Errorf("Code = %q, want social_banned", apiErr.Code)
	}
}

// TestDeleteAvatarUnavailableIsAnErrorAndImpliesNothingRemoved pins the
// retryable 503. The row is UNCHANGED on that status (purge-then-clear), so the
// call must return an error rather than a silent success.
func TestDeleteAvatarUnavailableIsAnErrorAndImpliesNothingRemoved(t *testing.T) {
	t.Parallel()

	const body = `{"error":"avatar_unavailable","message":"picture changes are unavailable right now — please try again later"}`

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(body))
	})

	err := c.DeleteAvatar(context.Background())
	if err == nil {
		t.Fatal("expected an error for a 503, got nil — the avatar is still set")
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *APIError", err)
	}
	if apiErr.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("StatusCode = %d, want 503", apiErr.StatusCode)
	}
	if apiErr.Code != "avatar_unavailable" {
		t.Errorf("Code = %q, want avatar_unavailable", apiErr.Code)
	}
}

// TestDeleteAvatarGeneratedOperationDecodesModeledBodies proves the GENERATED
// surface is wired all the way through: the operationId-derived
// DeleteAvatarWithResponse exists and its 403/503 response structs decode the
// spec's modeled envelopes. This is the assertion that would fail if the spec
// copy went stale and the operation were dropped.
func TestDeleteAvatarGeneratedOperationDecodesModeledBodies(t *testing.T) {
	t.Parallel()

	t.Run("403", func(t *testing.T) {
		t.Parallel()

		const body = `{"error":"social_banned","message":"paused"}`

		c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(body))
		})

		resp, err := c.cloudGen.DeleteAvatarWithResponse(context.Background())
		if err != nil {
			t.Fatalf("DeleteAvatarWithResponse: %v", err)
		}
		if resp.StatusCode() != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", resp.StatusCode())
		}
		if resp.JSON403 == nil {
			t.Fatal("JSON403 not decoded — the modeled 403 envelope is missing from the generated client")
		}
	})

	t.Run("503", func(t *testing.T) {
		t.Parallel()

		const body = `{"error":"avatar_unavailable","message":"try later"}`

		c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(body))
		})

		resp, err := c.cloudGen.DeleteAvatarWithResponse(context.Background())
		if err != nil {
			t.Fatalf("DeleteAvatarWithResponse: %v", err)
		}
		if resp.StatusCode() != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", resp.StatusCode())
		}
		if resp.JSON503 == nil {
			t.Fatal("JSON503 not decoded — the modeled 503 envelope is missing from the generated client")
		}
	})
}
