package soulbits

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/harmony-ai-solutions/soulbits-api-client-go/gen"
)

// ---------------------------------------------------------------------------
// Registration & Login
// ---------------------------------------------------------------------------

// Register creates a new account. Returns 202 Accepted on success (email
// verification sent). No token is returned at this stage.
func (c *Client) Register(ctx context.Context, email, password string, displayName *string) (*gen.Message, error) {
	body := gen.PostV1AuthRegisterJSONRequestBody(gen.PostV1AuthRegisterJSONBody{
		Email:       openapiEmail(email),
		Password:    password,
		DisplayName: displayName,
	})
	resp, err := c.cloudGen.PostV1AuthRegisterWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("register request: %w", err)
	}
	return checkOK(resp.JSON202, resp.Body, resp.HTTPResponse)
}

// Login authenticates with email and password. Returns a token pair.
// The account must have email_verified=true.
func (c *Client) Login(ctx context.Context, email, password string) (*gen.TokenResponse, error) {
	body := gen.PostV1AuthLoginJSONRequestBody(gen.PostV1AuthLoginJSONBody{
		Email:    openapiEmail(email),
		Password: password,
	})
	resp, err := c.cloudGen.PostV1AuthLoginWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("login request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// Refresh refreshes the PASETO token using the stored refresh token.
// This is only available when the client was configured with a PasetoAuth
// strategy. If using API key auth, this method will return an error.
func (c *Client) Refresh(ctx context.Context) (*gen.TokenResponse, error) {
	paseto, ok := c.auth.(*PasetoAuth)
	if !ok {
		return nil, fmt.Errorf("refresh requires PASETO auth strategy, but current auth is %T", c.auth)
	}

	body := gen.PostV1AuthRefreshJSONRequestBody(gen.PostV1AuthRefreshJSONBody{
		RefreshToken: paseto.RefreshToken(),
	})
	resp, err := c.cloudGen.PostV1AuthRefreshWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("refresh request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// Logout revokes refresh tokens and writes a PASETO cutoff.
// If refreshToken is provided, only that token is revoked; otherwise all are.
func (c *Client) Logout(ctx context.Context, refreshToken *string) (*gen.Message, error) {
	body := gen.PostV1AuthLogoutJSONRequestBody(gen.PostV1AuthLogoutJSONBody{
		RefreshToken: refreshToken,
	})
	resp, err := c.cloudGen.PostV1AuthLogoutWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("logout request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// ---------------------------------------------------------------------------
// OAuth
// ---------------------------------------------------------------------------

// GoogleSignIn validates a Google id_token (native/Android).
func (c *Client) GoogleSignIn(ctx context.Context, idToken string) (*gen.TokenResponse, error) {
	body := gen.PostV1AuthGoogleJSONRequestBody(gen.PostV1AuthGoogleJSONBody{IdToken: idToken})
	resp, err := c.cloudGen.PostV1AuthGoogleWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("google sign-in request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// GoogleSignInWeb exchanges an authorization code for a token (web OAuth code flow).
func (c *Client) GoogleSignInWeb(ctx context.Context, authCode, redirectURI string, codeVerifier *string) (*gen.TokenResponse, error) {
	body := gen.PostV1AuthGoogleWebJSONRequestBody(gen.PostV1AuthGoogleWebJSONBody{
		AuthCode:     authCode,
		RedirectUri:  redirectURI,
		CodeVerifier: codeVerifier,
	})
	resp, err := c.cloudGen.PostV1AuthGoogleWebWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("google sign-in web request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// AppleSignIn validates an Apple identity_token (native/iOS).
func (c *Client) AppleSignIn(ctx context.Context, identityToken string) (*gen.TokenResponse, error) {
	body := gen.PostV1AuthAppleJSONRequestBody(gen.PostV1AuthAppleJSONBody{IdentityToken: identityToken})
	resp, err := c.cloudGen.PostV1AuthAppleWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("apple sign-in request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// AppleSignInWeb exchanges an authorization code for a token (web OAuth code flow).
func (c *Client) AppleSignInWeb(ctx context.Context, code, redirectURI string) (*gen.TokenResponse, error) {
	body := gen.PostV1AuthAppleWebJSONRequestBody(gen.PostV1AuthAppleWebJSONBody{
		Code:        code,
		RedirectUri: redirectURI,
	})
	resp, err := c.cloudGen.PostV1AuthAppleWebWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("apple sign-in web request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// ---------------------------------------------------------------------------
// Profile
// ---------------------------------------------------------------------------

// Me returns the current user's profile.
//
// The response includes the phase-09.3 additions — Username, Bio, and
// TouAcceptedAt. TouAcceptedAt is nil until the Terms of Use are accepted, which
// is the signal the app uses to open the ToU sheet proactively rather than
// waiting for a 403 tou_acceptance_required from the first post.
func (c *Client) Me(ctx context.Context) (*gen.UserProfile, error) {
	resp, err := c.cloudGen.GetMeWithResponse(ctx)
	if err != nil {
		return nil, fmt.Errorf("me request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// UpdateProfile updates the current user's profile (only display_name is mutable).
//
// Deprecated for identity edits: use UpdateMe, which can carry username and bio
// in ONE all-or-nothing PATCH. This helper is retained because display_name-only
// updates are the common case and it keeps callers that predate phase 09.3
// compiling unchanged.
func (c *Client) UpdateProfile(ctx context.Context, displayName string) (*gen.UserProfile, error) {
	return c.UpdateMe(ctx, gen.UpdateMeJSONBody{DisplayName: &displayName})
}

// UpdateMe edits the caller's identity in one all-or-nothing PATCH.
//
// POINTER SEMANTICS: a nil field is UNCHANGED. A form editing only the display
// name must not send a handle it did not touch.
//
// All-or-nothing: a taken handle, an over-long bio, or a classifier flag leaves
// EVERY typed value unsaved and one field to fix — never a partial write.
//
// AvatarURL is deliberately NOT exposed here. That write path is retired and
// supplying it is 400 avatar_url_not_accepted; use UploadAvatar. The field stays
// present on gen.UpdateMeJSONBody only so an old client's body decodes.
//
// Errors carry the social plane's errCode values — username_invalid,
// username_reserved, username_taken (409), bio_too_long, rename_cooldown (429,
// with the SERVER-computed until instant — never start a client timer),
// content_rejected (422), moderation_unavailable (503), social_banned (403, the
// D-SOC-17 freeze) and profile_edit_unavailable (503, ban state unreadable and
// therefore retryable).
func (c *Client) UpdateMe(ctx context.Context, body gen.UpdateMeJSONBody) (*gen.UserProfile, error) {
	resp, err := c.cloudGen.UpdateMeWithResponse(ctx, gen.UpdateMeJSONRequestBody(body))
	if err != nil {
		return nil, fmt.Errorf("update profile request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// UploadAvatar stores a new profile picture from a base64 data URL.
//
// The declared MIME type is NOT trusted: the server sniffs the bytes against a
// configured allow-list. Over the size cap is 413 avatar_too_large; a sniffed
// type outside it is 415 avatar_unsupported_type; storage or CDN unconfigured
// is 503 avatar_unavailable.
//
// The response carries the SERVED url — the value now in users.avatar_url — so
// no second request is needed to render it.
//
// Also covered by the D-SOC-17 freeze: 403 social_banned while paused.
func (c *Client) UploadAvatar(ctx context.Context, imageDataURL string) (*gen.AvatarUploadResponse, error) {
	resp, err := c.cloudGen.UploadAvatarWithResponse(ctx, gen.UploadAvatarJSONRequestBody(
		gen.AvatarUploadRequest{ImageDataUrl: imageDataURL},
	))
	if err != nil {
		return nil, fmt.Errorf("avatar upload request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// AcceptTermsOfUse records the caller's Terms-of-Use acceptance.
//
// NO BODY: the acceptance is a fact about the authenticated caller, not a
// payload — there is no version to store, no signature to capture, and no field
// a client could get wrong.
//
// Idempotent, and the FIRST acceptance instant is preserved on a repeat call
// because that date is the legal record. Answers 204 with no body.
//
// Not subject to the D-SOC-17 ban freeze: acceptance is the REMEDY for the state
// that blocks posting, and freezing it would trap the user in a loop.
func (c *Client) AcceptTermsOfUse(ctx context.Context) error {
	resp, err := c.cloudGen.AcceptTermsOfUseWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("terms-of-use acceptance request: %w", err)
	}
	if resp.HTTPResponse == nil {
		return errors.New("terms-of-use acceptance: empty response")
	}
	if resp.HTTPResponse.StatusCode == http.StatusNoContent {
		return nil
	}
	// Any other status with no modeled body still needs to surface its error
	// envelope rather than returning nil.
	_, err = checkOK[struct{}](nil, resp.Body, resp.HTTPResponse)
	return err
}

// DeleteAvatar removes the caller's profile picture.
//
// The stored object is purged (every version) and `users.avatar_url` is reset
// to the empty string. Removal is its OWN operation because `avatar_url` is a
// RETIRED write on UpdateMe: that retirement is what makes a caller-chosen
// avatar URL impossible, and it also closed the only path that could unset the
// field. This endpoint is the answer — the column is only ever CLEARED here,
// never set to a caller-supplied value, so the property holds.
//
// NO BODY, NO TARGET ID: a caller can only ever remove its own picture. That is
// not a validation but an absence of input, so it cannot be aimed elsewhere.
//
// IDEMPOTENT: answers 204 when a picture is set AND when none is, so a retried
// or double-fired removal never surfaces as a failure.
//
// ORDERING IS PURGE-THEN-CLEAR, the inverse of the upload, for the same reason:
// clearing first would leave bytes fetchable from a public-read URL with nothing
// pointing at them. A purge failure therefore leaves the row untouched and the
// request retryable — on a 503 the avatar is still set, so a caller must not
// render "removed".
//
// The D-SOC-17 freeze covers this endpoint exactly as it covers the upload: a
// banned caller gets 403 `social_banned`, or the retryable 503
// `profile_edit_unavailable` when the ban state cannot be read.
func (c *Client) DeleteAvatar(ctx context.Context) error {
	resp, err := c.cloudGen.DeleteAvatarWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("avatar removal request: %w", err)
	}
	if resp.HTTPResponse == nil {
		return errors.New("avatar removal: empty response")
	}
	if resp.HTTPResponse.StatusCode == http.StatusNoContent {
		return nil
	}
	// Any other status with no modeled body still needs to surface its error
	// envelope rather than returning nil.
	_, err = checkOK[struct{}](nil, resp.Body, resp.HTTPResponse)
	return err
}

// ChangePassword changes the current user's password. Writes a Valkey cutoff
// that forces re-login everywhere.
func (c *Client) ChangePassword(ctx context.Context, oldPassword, newPassword string) (*gen.Message, error) {
	body := gen.PutV1AuthPasswordJSONRequestBody(gen.PutV1AuthPasswordJSONBody{
		OldPassword: oldPassword,
		NewPassword: newPassword,
	})
	resp, err := c.cloudGen.PutV1AuthPasswordWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("change password request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// LinkGoogle links a Google identity to the current account.
func (c *Client) LinkGoogle(ctx context.Context, idToken string) (*gen.Message, error) {
	body := gen.PostV1AuthLinkGoogleJSONRequestBody(gen.PostV1AuthLinkGoogleJSONBody{IdToken: idToken})
	resp, err := c.cloudGen.PostV1AuthLinkGoogleWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("link google request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// UnlinkGoogle unlinks the Google identity from the current account.
func (c *Client) UnlinkGoogle(ctx context.Context) error {
	resp, err := c.cloudGen.DeleteV1AuthLinkGoogleWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("unlink google request: %w", err)
	}
	return responseError(resp.Body, resp.HTTPResponse)
}

// LinkApple links an Apple identity to the current account.
func (c *Client) LinkApple(ctx context.Context, identityToken string) (*gen.Message, error) {
	body := gen.PostV1AuthLinkAppleJSONRequestBody(gen.PostV1AuthLinkAppleJSONBody{IdentityToken: identityToken})
	resp, err := c.cloudGen.PostV1AuthLinkAppleWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("link apple request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// UnlinkApple unlinks the Apple identity from the current account.
func (c *Client) UnlinkApple(ctx context.Context) error {
	resp, err := c.cloudGen.DeleteV1AuthLinkAppleWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("unlink apple request: %w", err)
	}
	return responseError(resp.Body, resp.HTTPResponse)
}

// ---------------------------------------------------------------------------
// Email verification
// ---------------------------------------------------------------------------

// VerifyEmail verifies an email address with a verification token.
// Returns a token pair on success.
func (c *Client) VerifyEmail(ctx context.Context, token string) (*gen.TokenResponse, error) {
	params := gen.GetV1AuthVerifyParams{Token: token}
	resp, err := c.cloudGen.GetV1AuthVerifyWithResponse(ctx, &params)
	if err != nil {
		return nil, fmt.Errorf("verify email request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}

// ResendVerification resends the verification email. Per-user 60s cooldown.
func (c *Client) ResendVerification(ctx context.Context, email string) (*gen.Message, error) {
	body := gen.PostV1AuthResendVerificationJSONRequestBody(gen.PostV1AuthResendVerificationJSONBody{
		Email: openapiEmail(email),
	})
	resp, err := c.cloudGen.PostV1AuthResendVerificationWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("resend verification request: %w", err)
	}
	return checkOK(resp.JSON202, resp.Body, resp.HTTPResponse)
}

// ---------------------------------------------------------------------------
// Password reset
// ---------------------------------------------------------------------------

// RequestPasswordReset requests a password reset email.
func (c *Client) RequestPasswordReset(ctx context.Context, email string) (*gen.Message, error) {
	body := gen.PostV1AuthPasswordResetRequestJSONRequestBody(gen.PostV1AuthPasswordResetRequestJSONBody{
		Email: openapiEmail(email),
	})
	resp, err := c.cloudGen.PostV1AuthPasswordResetRequestWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("password reset request: %w", err)
	}
	return checkOK(resp.JSON202, resp.Body, resp.HTTPResponse)
}

// ConfirmPasswordReset confirms a password reset with a token and new password.
func (c *Client) ConfirmPasswordReset(ctx context.Context, token, newPassword string) (*gen.Message, error) {
	body := gen.PostV1AuthPasswordResetConfirmJSONRequestBody(gen.PostV1AuthPasswordResetConfirmJSONBody{
		Token:       token,
		NewPassword: newPassword,
	})
	resp, err := c.cloudGen.PostV1AuthPasswordResetConfirmWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("password reset confirm request: %w", err)
	}
	return checkOK(resp.JSON200, resp.Body, resp.HTTPResponse)
}
