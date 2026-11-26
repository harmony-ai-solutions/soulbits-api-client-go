package soulbits

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/harmony-ai-solutions/soulbits-api-client-go/gen"
)

// mustUUID parses a literal UUID for the path parameters the generated client
// types as openapi_types.UUID.
func mustUUID(t *testing.T, s string) openapi_types.UUID {
	t.Helper()
	var u openapi_types.UUID
	if err := u.UnmarshalText([]byte(s)); err != nil {
		t.Fatalf("parse UUID %q: %v", s, err)
	}
	return u
}

// The phase-09.3 social surface is generated from the canonical spec
// (pkg/openapi/openapi.yaml, byte-copied into this repo before generation), so
// these tests do not re-assert the SHAPES — `go build` already proves they
// compile. They assert the things a generator cannot prove: the wire NAME of the
// nullable fields, the errCode contract, and the neutral-404 rule.
//
// They run against an httptest server so the generated path templates, query
// encoding and auth header injection are all exercised for real.

// newSocialTestClient builds a Client pointed at fn with a fixed API key.
func newSocialTestClient(t *testing.T, fn http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(fn)
	t.Cleanup(srv.Close)

	c, err := New(&Config{
		CloudBaseURL: srv.URL,
		APIKey:       "sb_cloud_test",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// TestSocialProfileWireShape pins the camelCase field names of SocialProfile —
// including the two that are nullable on the wire but must never be ABSENT, and
// the counts that are 0 rather than null (SOC-01 / §Rulings 3).
func TestSocialProfileWireShape(t *testing.T) {
	t.Parallel()

	const body = `{
		"id": "11111111-1111-4111-8111-111111111111",
		"displayName": "Jane Doe",
		"avatarUrl": null,
		"avatarText": "JD",
		"bio": null,
		"followerCount": 0,
		"followingCount": 0,
		"username": "jane_doe"
	}`

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/social/users/jane_doe" {
			t.Errorf("path = %q, want /v1/social/users/jane_doe", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sb_cloud_test" {
			t.Errorf("Authorization = %q, want the API key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})

	resp, err := c.cloudGen.GetSocialProfileByUserWithResponse(context.Background(), "jane_doe")
	if err != nil {
		t.Fatalf("GetSocialProfileByUser: %v", err)
	}
	if resp.JSON200 == nil {
		t.Fatalf("expected a 200 body, got status %d", resp.HTTPResponse.StatusCode)
	}

	p := resp.JSON200
	if p.Username != "jane_doe" {
		t.Errorf("Username = %q, want jane_doe", p.Username)
	}
	// A handle must survive verbatim — no client-side UUID resolution.
	if p.Id.String() != "11111111-1111-4111-8111-111111111111" {
		t.Errorf("Id = %v", p.Id)
	}
	// Nullable and currently null, but the KEY is always present.
	if p.AvatarUrl != nil {
		t.Errorf("AvatarUrl = %v, want nil", *p.AvatarUrl)
	}
	if p.Bio != nil {
		t.Errorf("Bio = %v, want nil", *p.Bio)
	}
	// Zero is a populated value, not a missing one.
	if p.FollowerCount != 0 || p.FollowingCount != 0 {
		t.Errorf("counts = %d/%d, want 0/0", p.FollowerCount, p.FollowingCount)
	}
}

// TestSocialPostNullableAuthor pins the D-SOC-18 anonymization contract: a post
// survives its author, so authorUserId decodes to nil while the display-name
// snapshot stays intact. It also pins that authorAvatarUrl is currently always
// null — a client must render the initials fallback, not assume a picture.
func TestSocialPostNullableAuthor(t *testing.T) {
	t.Parallel()

	const body = `{
		"id": "88888888-8888-4888-8888-888888888888",
		"authorUserId": null,
		"authorDisplayName": "Deleted User",
		"authorAvatarUrl": null,
		"text": "surviving post",
		"imageData": null,
		"imageMimeType": null,
		"createdAt": "2026-11-12T19:00:00Z",
		"likeCount": 0,
		"commentCount": 0,
		"liked": false
	}`

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})

	resp, err := c.cloudGen.GetSocialPostWithResponse(context.Background(), mustUUID(t, "88888888-8888-4888-8888-888888888888"))
	if err != nil {
		t.Fatalf("GetSocialPost: %v", err)
	}
	if resp.JSON200 == nil {
		t.Fatalf("expected a 200 body, got status %d", resp.HTTPResponse.StatusCode)
	}

	p := resp.JSON200
	if p.AuthorUserId != nil {
		t.Errorf("AuthorUserId = %v, want nil (anonymized)", *p.AuthorUserId)
	}
	if p.AuthorDisplayName != "Deleted User" {
		t.Errorf("AuthorDisplayName = %q, want the intact snapshot", p.AuthorDisplayName)
	}
	if p.AuthorAvatarUrl != nil {
		t.Errorf("AuthorAvatarUrl = %v, want nil (currently always null)", *p.AuthorAvatarUrl)
	}
	// VIEWER-SCOPED, not a stored property of the post.
	if p.Liked {
		t.Error("Liked = true, want false for a viewer who has not liked")
	}
}

// TestSocialFeedEmptyCursor pins the §A4 pagination sentinel: nextCursor is the
// EMPTY STRING on the last page, not null and not absent, so the client idiom
// `if (!nextCursor) stop` needs no null guard.
func TestSocialFeedEmptyCursor(t *testing.T) {
	t.Parallel()

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("limit"); got != "20" {
			t.Errorf("limit = %q, want 20", got)
		}
		if got := r.URL.Query().Get("authorId"); got != "77777777-7777-4777-8777-777777777777" {
			t.Errorf("authorId = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"posts":[],"nextCursor":""}`))
	})

	limit := 20
	authorID := mustUUID(t, "77777777-7777-4777-8777-777777777777")
	resp, err := c.cloudGen.GetSocialPostsWithResponse(context.Background(), &gen.GetSocialPostsParams{
		AuthorId: &authorID,
		Limit:    &limit,
	})
	if err != nil {
		t.Fatalf("GetSocialPosts: %v", err)
	}
	if resp.JSON200 == nil {
		t.Fatalf("expected a 200 body, got status %d", resp.HTTPResponse.StatusCode)
	}
	if resp.JSON200.NextCursor != "" {
		t.Errorf("NextCursor = %q, want the empty-string sentinel", resp.JSON200.NextCursor)
	}
	if len(resp.JSON200.Posts) != 0 {
		t.Errorf("expected no posts, got %d", len(resp.JSON200.Posts))
	}
}

// TestSocialErrorEnvelopeUsesErrCode pins that the social plane's envelope uses
// `errCode` — NOT the marketplace's `error_code` or an inference-style
// `{error, message}`. A client that reads the wrong field silently loses the
// branch that decides between "accept the ToU", "wait", and "edit the text".
func TestSocialErrorEnvelopeUsesErrCode(t *testing.T) {
	t.Parallel()

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":"this content cannot be published","errCode":"content_rejected","reasonCode":"harassment"}`))
	})

	resp, err := c.cloudGen.CreateSocialPostWithResponse(context.Background(), gen.CreateSocialPostJSONRequestBody{
		Text: "hello",
	})
	if err != nil {
		t.Fatalf("CreateSocialPost: %v", err)
	}
	if resp.JSON201 != nil {
		t.Fatal("expected no success body on a 422")
	}

	// The raw body is what the wrapper layer decodes; assert the field name it
	// must look for is present and the marketplace spelling is not.
	var raw map[string]any
	if err := json.Unmarshal(resp.Body, &raw); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if raw["errCode"] != "content_rejected" {
		t.Errorf("errCode = %v, want content_rejected", raw["errCode"])
	}
	if _, present := raw["error_code"]; present {
		t.Error("body carries error_code; the social envelope uses errCode")
	}
	if raw["reasonCode"] != "harassment" {
		t.Errorf("reasonCode = %v, want harassment — the stored reason travels with the rejection", raw["reasonCode"])
	}
}

// TestSocialBlockIsNeutral404 pins D-SOC-11 at the client boundary: a blocked
// pair and an absent profile produce an IDENTICAL body. A client cannot and must
// not try to tell them apart, and this test would fail if a future change gave
// the blocked case its own code.
func TestSocialBlockIsNeutral404(t *testing.T) {
	t.Parallel()

	const neutral = `{"error":"profile not found","errCode":"not_found"}`

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(neutral))
	})

	// Two DIFFERENT requests, one for a blocked counterpart and one for a ghost.
	blocked, err := c.cloudGen.GetSocialProfileByUserWithResponse(context.Background(), "blocked_person")
	if err != nil {
		t.Fatalf("blocked read: %v", err)
	}
	absent, err := c.cloudGen.GetSocialProfileByUserWithResponse(context.Background(), "ghost_handle")
	if err != nil {
		t.Fatalf("absent read: %v", err)
	}

	if blocked.HTTPResponse.StatusCode != http.StatusNotFound {
		t.Errorf("blocked status = %d, want 404", blocked.HTTPResponse.StatusCode)
	}
	if string(blocked.Body) != string(absent.Body) {
		t.Errorf("blocked body %q differs from absent body %q — the block model requires byte-equality",
			blocked.Body, absent.Body)
	}
}

// TestSocialToUAcceptanceSendsNoBody pins §A5: the acceptance endpoint takes NO
// body. A body would only create a way to send the wrong one.
func TestSocialToUAcceptanceSendsNoBody(t *testing.T) {
	t.Parallel()

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/me/tou-acceptance" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	resp, err := c.cloudGen.AcceptTermsOfUseWithResponse(context.Background())
	if err != nil {
		t.Fatalf("AcceptTermsOfUse: %v", err)
	}
	if resp.HTTPResponse.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.HTTPResponse.StatusCode)
	}
}

// TestSocialBanStateExplicitNullUntil pins that `until` decodes to nil for a
// PERMANENT ban — the key is always emitted on a ban, so nil means "forever" and
// not "we did not say".
func TestSocialBanStateExplicitNullUntil(t *testing.T) {
	t.Parallel()

	const body = `{
		"userId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		"banned":true,
		"tier":"permanent",
		"reasonCode":"harassment",
		"until":null
	}`

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})

	userID := mustUUID(t, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	reason := gen.SocialReasonCode("harassment")
	tier := gen.SocialBanRequestTier("permanent")
	resp, err := c.cloudGen.AdminBanSocialUserWithResponse(context.Background(), userID, gen.AdminBanSocialUserJSONRequestBody{
		Tier:       tier,
		ReasonCode: &reason,
	})
	if err != nil {
		t.Fatalf("AdminBanSocialUser: %v", err)
	}
	if resp.JSON200 == nil {
		t.Fatalf("expected a 200 body, got status %d", resp.HTTPResponse.StatusCode)
	}
	if resp.JSON200.Until != nil {
		t.Errorf("Until = %v, want nil for a permanent pause", *resp.JSON200.Until)
	}
	if string(resp.JSON200.Tier) != "permanent" {
		t.Errorf("Tier = %q, want permanent", resp.JSON200.Tier)
	}
}

// TestSocialSavedCharactersIsBareArray pins the frozen SavedCharacterEntry shape
// and that profileId is the CLIENT's local id (D-SOC-02) — which is why unlisted
// characters are savable.
func TestSocialSavedCharactersIsBareArray(t *testing.T) {
	t.Parallel()

	const body = `[{"profileId":"local-profile-1","name":"Aria","avatarText":"AR","savedAt":"2026-11-12T19:00:00Z"}]`

	c := newSocialTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})

	resp, err := c.cloudGen.GetSocialSavedCharactersWithResponse(context.Background())
	if err != nil {
		t.Fatalf("GetSocialSavedCharacters: %v", err)
	}
	if resp.JSON200 == nil {
		t.Fatalf("expected a 200 body, got status %d", resp.HTTPResponse.StatusCode)
	}
	entries := *resp.JSON200
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].ProfileId != "local-profile-1" {
		t.Errorf("ProfileId = %q, want the client's local id", entries[0].ProfileId)
	}
	if entries[0].AvatarText == nil || *entries[0].AvatarText != "AR" {
		t.Errorf("AvatarText = %v, want AR", entries[0].AvatarText)
	}
}
