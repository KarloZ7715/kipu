package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

// PrincipalBody is the authenticated user and tenant identity returned by auth operations.
type PrincipalBody struct {
	TenantID       uuid.UUID `json:"tenant_id" doc:"Authenticated tenant ID."`
	UserID         uuid.UUID `json:"user_id" doc:"Authenticated user ID."`
	FullName       string    `json:"full_name" doc:"User display name."`
	Role           string    `json:"role" enum:"owner,admin,cashier,warehouse" doc:"Fixed user role."`
	EnabledModules []string  `json:"enabled_modules" nullable:"false" doc:"Optional modules enabled for the business, such as lots."`
	// Device is null unless the session is bound to a trusted device.
	Device                   *PrincipalDeviceBody `json:"device" doc:"Trusted device the session is bound to, or null."`
	PolicyAcceptanceRequired bool                 `json:"policy_acceptance_required" doc:"Whether the user must accept the privacy policy before doing anything else."`
}

// PrincipalDeviceBody is the trusted device of a session.
type PrincipalDeviceBody struct {
	_              struct{}   `nullable:"true"`
	ID             uuid.UUID  `json:"id" doc:"Device ID."`
	Name           string     `json:"name" doc:"Device name."`
	CashRegisterID *uuid.UUID `json:"cash_register_id" nullable:"true" doc:"Register of the device, or null when it has none or it is inactive."`
}

// SignInOutput is a PrincipalOutput that can also set the device cookie, next
// to the session cookie that the session manager writes.
type SignInOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
	Body      PrincipalBody
}

// PrincipalOutput wraps PrincipalBody for Huma JSON responses.
type PrincipalOutput struct {
	Body PrincipalBody
}

// LoginInput is the request payload for POST /auth/login.
type LoginInput struct {
	DeviceToken string `cookie:"kipu_device" doc:"Token of this browser, when it is a trusted device."`
	Body        struct {
		Email    string `json:"email" format:"email" maxLength:"254" doc:"User email address."`
		Password string `json:"password" minLength:"1" maxLength:"256" doc:"User password."`
	}
}

// PasswordSetupInput is the request payload for POST /auth/password-setup.
type PasswordSetupInput struct {
	Body struct {
		Email    string `json:"email" format:"email" maxLength:"254" doc:"Email of the user the access was created for."`
		Token    string `json:"token" minLength:"1" maxLength:"64" doc:"One-time access token, from the link."`
		Password string `json:"password" minLength:"10" maxLength:"256" doc:"New password."`
	}
}

func principalOutput(p auth.Principal) *PrincipalOutput {
	return &PrincipalOutput{Body: principalBody(p)}
}

func principalBody(p auth.Principal) PrincipalBody {
	body := PrincipalBody{
		TenantID:       p.TenantID,
		UserID:         p.UserID,
		FullName:       p.FullName,
		Role:           p.Role,
		EnabledModules: p.EnabledModules,

		PolicyAcceptanceRequired: p.PolicyAcceptanceRequired,
	}
	if d := p.Device; d != nil {
		body.Device = &PrincipalDeviceBody{ID: d.ID, Name: d.Name, CashRegisterID: d.CashRegisterID}
	}
	return body
}

// sessionSecurity declares that a Huma operation requires any authenticated
// session. Use requireRoles when the operation is restricted to specific roles.
func sessionSecurity() []map[string][]string {
	return []map[string][]string{{sessionSecurityScheme: {}}}
}

// requireRoles declares that a Huma operation requires an authenticated session
// whose user holds one of the listed fixed roles (at least one role required).
func requireRoles(role string, more ...string) []map[string][]string {
	roles := append([]string{role}, more...)
	return []map[string][]string{{sessionSecurityScheme: roles}}
}

// allowedRoles reports whether op requires a session and, if so, which roles
// are permitted (nil/empty slice means any authenticated role).
func allowedRoles(op *huma.Operation) (needsSession bool, roles []string) {
	if op == nil {
		return false, nil
	}
	for _, req := range op.Security {
		scopes, ok := req[sessionSecurityScheme]
		if !ok {
			continue
		}
		needsSession = true
		if len(scopes) == 0 {
			return true, nil
		}
		roles = append(roles, scopes...)
	}
	return needsSession, roles
}

// policyDueAllowed marks an operation that a user can call before accepting the
// privacy policy.
const policyDueAllowed = "policy_due_allowed"

// allowWhilePolicyDue is the Metadata of an operation marked with
// policyDueAllowed.
func allowWhilePolicyDue() map[string]any { return map[string]any{policyDueAllowed: true} }

// policyCheck marks the principal of a new session that still has to accept the
// privacy policy, when the server requires it.
type policyCheck struct {
	db       auth.DB
	required bool
}

func (c policyCheck) mark(ctx context.Context, p *auth.Principal) error {
	if !c.required {
		return nil
	}
	accepted, err := auth.HasAcceptedPolicy(ctx, c.db, p.TenantID, p.UserID, auth.CurrentUserPolicyVersion)
	if err != nil {
		return err
	}
	p.PolicyAcceptanceRequired = !accepted
	return nil
}

// requireSession enforces session authentication and optional role scopes on
// every operation that declares the "session" security scheme. Tenant and user
// IDs are read exclusively from the server-side session and verified live
// against Postgres. Whether the privacy policy is still to be accepted is read
// from the session, which costs no query.
func requireSession(api huma.API, db auth.DB, sessions *scs.SessionManager, policyRequired bool) func(ctx huma.Context, next func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		needsSession, roles := allowedRoles(ctx.Operation())
		if !needsSession {
			next(ctx)
			return
		}

		tenantID, userID, ok := auth.SessionIDs(ctx.Context(), sessions)
		if !ok {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required.")
			return
		}

		deviceID := auth.SessionDeviceID(ctx.Context(), sessions)
		principal, err := auth.Load(ctx.Context(), db, tenantID, userID, deviceID)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrTenantSuspended):
				_ = sessions.Destroy(ctx.Context())
				_ = huma.WriteErr(api, ctx, http.StatusForbidden, "This account is suspended.")
			case errors.Is(err, auth.ErrInvalidCredentials):
				_ = sessions.Destroy(ctx.Context())
				_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required.")
			case errors.Is(err, auth.ErrDeviceInvalid):
				// Revoking the device of one's own session saves it unbound
				// first, so a request that read it before must not destroy it.
				if auth.StoredDeviceID(ctx.Context(), sessions) == deviceID {
					_ = sessions.Destroy(ctx.Context())
				}
				_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required.")
			default:
				_ = huma.WriteErr(api, ctx, http.StatusInternalServerError, "Internal server error.")
			}
			return
		}

		if auth.SessionEnded(ctx.Context(), sessions, principal) {
			_ = sessions.Destroy(ctx.Context())
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required.")
			return
		}

		principal.PolicyAcceptanceRequired = policyRequired && auth.PolicyDue(ctx.Context(), sessions)
		if principal.PolicyAcceptanceRequired && ctx.Operation().Metadata[policyDueAllowed] != true {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "Privacy policy acceptance required.")
			return
		}

		if len(roles) > 0 && !auth.HasRole(principal.Role, roles...) {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "Insufficient permissions.")
			return
		}

		next(huma.WithContext(ctx, auth.WithPrincipal(ctx.Context(), principal)))
	}
}

// retryLater adds a Retry-After header of at least one second to err.
func retryLater(err huma.StatusError, wait time.Duration) error {
	seconds := max(1, int(math.Ceil(wait.Seconds())))
	return huma.ErrorWithHeaders(err, http.Header{"Retry-After": {strconv.Itoa(seconds)}})
}

func registerAuth(api huma.API, db auth.DB, sessions *scs.SessionManager, gate *auth.PasswordGate, limiter *loginLimiter, policy policyCheck) {
	huma.Register(api, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/auth/login",
		Summary:     "Log in with email and password",
		Description: "Authenticates a user, establishes an HTTP-only session cookie, and returns the active principal. " +
			"On a trusted device of the user's business the session is bound to it and its cookie is renewed; " +
			"a device cookie that will never work again is removed, and one of another business is left alone.",
		Tags: []string{"Auth"},
		Errors: []int{
			http.StatusUnauthorized, http.StatusForbidden,
			http.StatusTooManyRequests, http.StatusServiceUnavailable,
		},
	}, func(ctx context.Context, input *LoginInput) (*SignInOutput, error) {
		done, wait := limiter.admit(clientIPFromContext(ctx), input.Body.Email)
		if done == nil {
			return nil, retryLater(huma.Error429TooManyRequests("Too many login attempts. Try again later."), wait)
		}
		result := loginAborted
		defer func() { done(result) }()

		principal, err := auth.Login(ctx, db, gate, input.Body.Email, input.Body.Password)
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			result = loginRejected
			return nil, huma.Error401Unauthorized("Invalid email or password.")
		case errors.Is(err, auth.ErrTenantSuspended):
			return nil, huma.Error403Forbidden("This account is suspended.")
		case errors.Is(err, auth.ErrLoginBusy):
			return nil, retryLater(huma.Error503ServiceUnavailable("Too many logins in progress. Try again."), time.Second)
		case err != nil:
			return nil, huma.Error500InternalServerError("Authentication failed.")
		}
		result = loginAccepted
		if err := policy.mark(ctx, &principal); err != nil {
			return nil, huma.Error500InternalServerError("Authentication failed.")
		}

		device, cookie, err := auth.ResumeDevice(ctx, db, principal.TenantID, input.DeviceToken)
		if err != nil {
			return nil, huma.Error500InternalServerError("Authentication failed.")
		}
		principal.Device = device
		deviceID := uuid.Nil
		if device != nil {
			deviceID = device.ID
		}

		if err := auth.PutSession(ctx, sessions, principal, deviceID); err != nil {
			return nil, huma.Error500InternalServerError("Could not create session.")
		}

		out := &SignInOutput{Body: principalBody(principal)}
		switch cookie {
		case auth.RenewDeviceCookie:
			out.SetCookie = []http.Cookie{deviceCookie(sessions, input.DeviceToken)}
		case auth.ClearDeviceCookie:
			out.SetCookie = []http.Cookie{clearedDeviceCookie(sessions)}
		case auth.KeepDeviceCookie:
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "set-first-password",
		Method:        http.MethodPost,
		Path:          "/auth/password-setup",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Set the first password",
		Description:   "Spends a one-time access to set a new user's password. It does not log in, and it cannot reset an existing password.",
		Tags:          []string{"Auth"},
		Errors:        []int{http.StatusForbidden, http.StatusServiceUnavailable},
	}, func(ctx context.Context, input *PasswordSetupInput) (*struct{}, error) {
		err := auth.CompletePasswordSetup(ctx, db, gate, input.Body.Email, input.Body.Token, input.Body.Password)
		switch {
		case errors.Is(err, auth.ErrInvalidPasswordSetup):
			return nil, huma.Error403Forbidden("This access is not valid or has expired.")
		case errors.Is(err, auth.ErrPasswordLength):
			return nil, huma.Error422UnprocessableEntity("Password length is not valid.")
		case errors.Is(err, auth.ErrLoginBusy):
			return nil, retryLater(huma.Error503ServiceUnavailable("The server is busy. Try again."), time.Second)
		case err != nil:
			return nil, huma.Error500InternalServerError("Could not set the password.")
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/auth/logout",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Log out",
		Description:   "Destroys the current session and clears the session cookie.",
		Tags:          []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		if err := sessions.Destroy(ctx); err != nil {
			return nil, huma.Error500InternalServerError("Could not destroy session.")
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-me",
		Method:      http.MethodGet,
		Path:        "/auth/me",
		Summary:     "Get current authenticated user",
		Description: "Returns the authenticated user and tenant resolved from the session cookie.",
		Tags:        []string{"Auth"},
		Security:    sessionSecurity(),
		Metadata:    allowWhilePolicyDue(),
	}, func(ctx context.Context, _ *struct{}) (*PrincipalOutput, error) {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required.")
		}
		return principalOutput(principal), nil
	})
}
