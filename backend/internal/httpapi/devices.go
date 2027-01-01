package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
)

// deviceLoginLimits bounds POST /auth/device-pin-login. It has a limiter of its
// own, so PIN logins and password logins never block each other. The counter
// that LoginLimits calls email is keyed by the device here.
var deviceLoginLimits = LoginLimits{
	EmailFailures: 20,
	IPFailures:    60,
	FailureWindow: 15 * time.Minute,
	IPRequests:    60,
	RequestWindow: 5 * time.Minute,
}

// DeviceStatusInput is the request of GET /auth/device.
type DeviceStatusInput struct {
	DeviceToken string `cookie:"kipu_device" doc:"Token of this browser, when it is a trusted device."`
}

// AuthorizedDeviceBody is what the login screen of a trusted device shows.
type AuthorizedDeviceBody struct {
	_              struct{}      `nullable:"true"`
	ID             uuid.UUID     `json:"id" doc:"Device ID."`
	Name           string        `json:"name" doc:"Device name."`
	BusinessName   string        `json:"business_name" doc:"Legal name of the business."`
	CashRegisterID *uuid.UUID    `json:"cash_register_id" nullable:"true" doc:"Register of the device, or null when it has none or it is inactive."`
	Cashiers       []PINUserBody `json:"cashiers" nullable:"false" doc:"Active cashiers with a PIN, ordered by name."`
}

// DeviceStatusOutput is the response of GET /auth/device.
type DeviceStatusOutput struct {
	Body struct {
		Status string                `json:"status" enum:"none,authorized,expired,revoked" doc:"What the device cookie of this browser is worth."`
		Device *AuthorizedDeviceBody `json:"device" doc:"The trusted device when the status is authorized, else null."`
	}
}

// DevicePINLoginInput is the request of POST /auth/device-pin-login.
type DevicePINLoginInput struct {
	DeviceToken string `cookie:"kipu_device" doc:"Token of this trusted device."`
	Body        struct {
		UserID uuid.UUID `json:"user_id" doc:"Cashier to log in as, from GET /auth/device."`
		PIN    string    `json:"pin" pattern:"^[0-9]{4,6}$" doc:"The cashier's 4 to 6 digit PIN."`
	}
}

// DeviceRegisterBody is the register of a device.
type DeviceRegisterBody struct {
	_    struct{}  `nullable:"true"`
	ID   uuid.UUID `json:"id" doc:"Cash register ID."`
	Code string    `json:"code" doc:"Short code, unique in the business."`
	Name string    `json:"name" doc:"Display name."`
}

// DeviceBody is a trusted device of the business.
type DeviceBody struct {
	ID            uuid.UUID           `json:"id" doc:"Device ID."`
	Name          string              `json:"name" doc:"Device name."`
	CashRegister  *DeviceRegisterBody `json:"cash_register" doc:"Register of the device, or null without one."`
	CreatedByName string              `json:"created_by_name" doc:"Who authorized it."`
	CreatedAt     time.Time           `json:"created_at" doc:"When it was authorized."`
	LastUsedAt    *time.Time          `json:"last_used_at" doc:"Last login on it since it was authorized, or null."`
	ExpiresAt     time.Time           `json:"expires_at" doc:"When it stops being trusted unless someone logs in on it."`
	RevokedAt     *time.Time          `json:"revoked_at" doc:"When it was revoked, or null."`
	RevokedByName *string             `json:"revoked_by_name" doc:"Who revoked it, or null."`
	Status        string              `json:"status" enum:"active,expired,revoked" doc:"Whether cashiers can log in on it."`
	IsCurrent     bool                `json:"is_current" doc:"Whether it is the device of this session."`
}

type deviceListOutput struct {
	Body struct {
		Devices []DeviceBody `json:"devices" nullable:"false" doc:"Devices of the business, newest first."`
	}
}

type authorizeDeviceInput struct {
	DeviceToken string `cookie:"kipu_device" doc:"Token this browser already has, if any."`
	Body        struct {
		Name           string     `json:"name" minLength:"1" maxLength:"200" doc:"Name to tell the computer apart, 1 to 60 characters once trimmed."`
		CashRegisterID *uuid.UUID `json:"cash_register_id,omitempty" required:"false" nullable:"true" doc:"Active register this computer works as, if it has a fixed one."`
	}
}

type authorizeDeviceOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
	Body      DeviceBody
}

type revokeDeviceInput struct {
	ID uuid.UUID `path:"id" doc:"Device ID."`
}

type revokeDeviceOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

// deviceCookie carries the token of a trusted device. It outlives the session.
func deviceCookie(sessions *scs.SessionManager, token string) http.Cookie {
	return http.Cookie{ //nolint:gosec // G124: Secure follows COOKIE_SECURE, like the session cookie.
		Name:     auth.DeviceCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(auth.DeviceLifetime.Seconds()),
		HttpOnly: true,
		Secure:   sessions.Cookie.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func clearedDeviceCookie(sessions *scs.SessionManager) http.Cookie {
	c := deviceCookie(sessions, "") //nolint:gosec // G124: deviceCookie sets the attributes.
	c.MaxAge = -1
	return c
}

func deviceBody(d auth.Device) DeviceBody {
	body := DeviceBody{
		ID:            d.ID,
		Name:          d.Name,
		CreatedByName: d.CreatedByName,
		CreatedAt:     d.CreatedAt,
		LastUsedAt:    d.LastUsedAt,
		ExpiresAt:     d.ExpiresAt,
		RevokedAt:     d.RevokedAt,
		RevokedByName: d.RevokedByName,
		Status:        d.Status,
		IsCurrent:     d.IsCurrent,
	}
	if d.RegisterID != nil && d.RegisterCode != nil && d.RegisterName != nil {
		body.CashRegister = &DeviceRegisterBody{ID: *d.RegisterID, Code: *d.RegisterCode, Name: *d.RegisterName}
	}
	return body
}

func registerDevices(api huma.API, db auth.DB, sessions *scs.SessionManager, limiter *loginLimiter, policy policyCheck) {
	registerDeviceLogin(api, db, sessions, limiter, policy)
	registerDeviceManagement(api, db, sessions)
}

// registerDeviceLogin adds the operations that the login screen of a trusted
// device uses without a session: its cookie is what identifies the business.
func registerDeviceLogin(api huma.API, db auth.DB, sessions *scs.SessionManager, limiter *loginLimiter, policy policyCheck) {
	const (
		notAuthorized = "This computer is not authorized."
		suspended     = "This account is suspended."
	)

	huma.Register(api, huma.Operation{
		OperationID: "get-device-status",
		Method:      http.MethodGet,
		Path:        "/auth/device",
		Summary:     "Check whether this browser is a trusted device",
		Description: "Reads the device cookie, without a session and without changing anything. A trusted device also gets the business name and the cashiers who can log in on it.",
		Tags:        []string{"Auth"},
		Errors:      []int{http.StatusForbidden},
	}, func(ctx context.Context, input *DeviceStatusInput) (*DeviceStatusOutput, error) {
		found, err := auth.InspectDevice(ctx, db, input.DeviceToken, fiscal.BusinessName)
		switch {
		case errors.Is(err, auth.ErrTenantSuspended):
			return nil, huma.Error403Forbidden(suspended)
		case err != nil:
			return nil, huma.Error500InternalServerError("Could not check this computer.")
		}

		out := &DeviceStatusOutput{}
		out.Body.Status = string(found.Status)
		if found.Status != auth.DeviceAuthorized {
			return out, nil
		}
		cashiers := make([]PINUserBody, 0, len(found.Cashiers))
		for _, u := range found.Cashiers {
			cashiers = append(cashiers, PINUserBody(u))
		}
		out.Body.Device = &AuthorizedDeviceBody{
			ID:             found.Device.ID,
			Name:           found.Device.Name,
			BusinessName:   found.BusinessName,
			CashRegisterID: found.Device.CashRegisterID,
			Cashiers:       cashiers,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "device-pin-login",
		Method:      http.MethodPost,
		Path:        "/auth/device-pin-login",
		Summary:     "Log in as a cashier on a trusted device",
		Description: fmt.Sprintf(
			"Logs a cashier in with their PIN on a trusted device, without an email or password, and renews the device for %d days. "+
				"After %d wrong PINs in a row the cashier's PIN is locked for %d minutes, here and in POST /auth/pin-switch.",
			int(auth.DeviceLifetime.Hours()/24), auth.PINMaxAttempts, int(auth.PINLockout.Minutes()),
		),
		Tags: []string{"Auth"},
		Errors: []int{
			http.StatusUnauthorized, http.StatusForbidden,
			http.StatusTooManyRequests, http.StatusServiceUnavailable,
		},
	}, func(ctx context.Context, input *DevicePINLoginInput) (*SignInOutput, error) {
		device, err := auth.ResolveDevice(ctx, db, input.DeviceToken)
		switch {
		case errors.Is(err, auth.ErrDeviceInvalid):
			return nil, huma.Error401Unauthorized(notAuthorized)
		case errors.Is(err, auth.ErrTenantSuspended):
			return nil, huma.Error403Forbidden(suspended)
		case err != nil:
			return nil, huma.Error500InternalServerError("Authentication failed.")
		}

		done, wait := limiter.admit(clientIPFromContext(ctx), device.ID().String())
		if done == nil {
			return nil, retryLater(huma.Error429TooManyRequests("Too many login attempts. Try again later."), wait)
		}
		result := loginAborted
		defer func() { done(result) }()

		principal, err := auth.DevicePINLogin(ctx, db, device, input.Body.UserID, input.Body.PIN)
		switch {
		case errors.Is(err, auth.ErrInvalidPIN):
			result = loginRejected
			return nil, huma.Error403Forbidden("Invalid PIN.")
		case errors.Is(err, auth.ErrPINLocked):
			return nil, retryLater(
				huma.Error429TooManyRequests("Too many failed attempts. Try again later or log in with a password."),
				auth.PINRetryAfter(err))
		case errors.Is(err, auth.ErrLoginBusy):
			return nil, errPINBusy()
		case errors.Is(err, auth.ErrTenantSuspended):
			return nil, huma.Error403Forbidden(suspended)
		case errors.Is(err, auth.ErrDeviceInvalid):
			return nil, huma.Error401Unauthorized(notAuthorized)
		case err != nil:
			return nil, huma.Error500InternalServerError("Authentication failed.")
		}
		result = loginAccepted
		if err := policy.mark(ctx, &principal); err != nil {
			return nil, huma.Error500InternalServerError("Authentication failed.")
		}

		if err := auth.PutSession(ctx, sessions, principal, device.ID()); err != nil {
			return nil, huma.Error500InternalServerError("Could not create session.")
		}
		return &SignInOutput{
			SetCookie: []http.Cookie{deviceCookie(sessions, input.DeviceToken)},
			Body:      principalBody(principal),
		}, nil
	})
}

// registerDeviceManagement adds the operations of owners and admins on the
// trusted devices of their business.
func registerDeviceManagement(api huma.API, db auth.DB, sessions *scs.SessionManager) {
	managers := requireRoles(auth.RoleOwner, auth.RoleAdmin)
	tags := []string{"Devices"}

	huma.Register(api, huma.Operation{
		OperationID: "list-devices",
		Method:      http.MethodGet,
		Path:        "/devices",
		Summary:     "List trusted devices",
		Tags:        tags,
		Security:    managers,
	}, func(ctx context.Context, _ *struct{}) (*deviceListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		var current *uuid.UUID
		if p.Device != nil {
			current = &p.Device.ID
		}
		devices, err := auth.ListDevices(ctx, db, p.TenantID, current)
		if err != nil {
			return nil, huma.Error500InternalServerError("Could not list devices.")
		}
		out := &deviceListOutput{}
		out.Body.Devices = make([]DeviceBody, 0, len(devices))
		for _, d := range devices {
			out.Body.Devices = append(out.Body.Devices, deviceBody(d))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "authorize-device",
		Method:        http.MethodPost,
		Path:          "/devices",
		DefaultStatus: http.StatusCreated,
		Summary:       "Authorize this browser as a trusted device",
		Description: "Sets the device cookie and binds the current session to the device. An expired device of this browser " +
			"or with the same name is replaced, and one of another business is left as it is. " +
			"A browser that is already authorized, or a name in use, returns 409.",
		Tags:     tags,
		Security: managers,
		Errors:   []int{http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, input *authorizeDeviceInput) (*authorizeDeviceOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		device, token, err := auth.AuthorizeDevice(ctx, db, p, input.Body.Name, input.Body.CashRegisterID, input.DeviceToken)
		switch {
		case errors.Is(err, auth.ErrInvalidDeviceName):
			const msg = "must have 1 to 60 characters and no control characters"
			return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: "body.name", Message: msg})
		case errors.Is(err, auth.ErrInvalidRegister):
			const msg = "cash register not found or inactive"
			return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: "body.cash_register_id", Message: msg})
		case errors.Is(err, auth.ErrDeviceAlreadyAuthorized):
			return nil, huma.Error409Conflict("this browser is already an authorized device")
		case errors.Is(err, auth.ErrDeviceNameTaken):
			const msg = "device name already exists"
			return nil, huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.name", Message: msg})
		case err != nil:
			return nil, huma.Error500InternalServerError("Could not authorize the device.")
		}

		if err := auth.PutSession(ctx, sessions, p, device.ID); err != nil {
			return nil, huma.Error500InternalServerError("Could not update session.")
		}
		return &authorizeDeviceOutput{
			SetCookie: []http.Cookie{deviceCookie(sessions, token)},
			Body:      deviceBody(device),
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "revoke-device",
		Method:        http.MethodPost,
		Path:          "/devices/{id}/revoke",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Revoke a trusted device",
		Description: "Stops trusting the device for good and ends the sessions bound to it. Revoking the device of the current session " +
			"keeps that session, unbinds it, and removes the device cookie. Revoking it again changes nothing.",
		Tags:     tags,
		Security: managers,
		Errors:   []int{http.StatusNotFound},
	}, func(ctx context.Context, input *revokeDeviceInput) (*revokeDeviceOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		// The session is saved unbound before the device is revoked: a request
		// that reads it afterwards would otherwise find it revoked and end it.
		current := auth.SessionDeviceID(ctx, sessions) == input.ID
		if current {
			auth.UnbindDevice(ctx, sessions)
			if _, _, err := sessions.Commit(ctx); err != nil {
				return nil, huma.Error500InternalServerError("Could not update session.")
			}
		}

		err = auth.RevokeDevice(ctx, db, p, input.ID)
		if err != nil && current {
			auth.BindDevice(ctx, sessions, input.ID)
		}
		switch {
		case errors.Is(err, auth.ErrDeviceNotFound):
			return nil, huma.Error404NotFound("device not found")
		case err != nil:
			return nil, huma.Error500InternalServerError("Could not revoke the device.")
		}

		out := &revokeDeviceOutput{}
		if current {
			out.SetCookie = []http.Cookie{clearedDeviceCookie(sessions)}
		}
		return out, nil
	})
}
