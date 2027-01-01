package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	// SessionCookieName is the HTTP-only cookie carrying the opaque session token.
	SessionCookieName = "kipu_session"
	// SessionLifetime covers a full retail/POS shift without kicking out cashiers mid-sale.
	SessionLifetime = 12 * time.Hour

	sessionKeyTenantID = "tenant_id"
	sessionKeyUserID   = "user_id"
	sessionKeyVersion  = "version"
	sessionKeyDeviceID = "device_id"

	tenantStatusActive = "active"
)

var (
	// ErrInvalidCredentials is returned when email, password, or session state is invalid.
	ErrInvalidCredentials = errors.New("auth: invalid credentials")
	// ErrTenantSuspended is returned when the authenticated user's tenant is suspended.
	ErrTenantSuspended = errors.New("auth: tenant is suspended")
)

// DB combines query execution (for pre-auth auth_lookup) with transaction
// creation (for tenant-scoped queries via database.WithTenant). Both
// *pgxpool.Pool and pgx.Tx satisfy it.
type DB interface {
	store.DBTX
	database.Beginner
}

// Principal is the verified identity attached to an authenticated request context.
type Principal struct {
	TenantID uuid.UUID
	UserID   uuid.UUID
	FullName string
	Role     string
	// EnabledModules are the optional modules of the tenant, such as
	// inventory.ModuleLots. Only Login and Load set it.
	EnabledModules []string
	// SessionVersion is the users.session_version a session must have.
	SessionVersion int32
	// Device is the trusted device the session is bound to, or nil. Only
	// Login's caller, DevicePINLogin, and Load set it.
	Device *DeviceSummary
	// PolicyAcceptanceRequired keeps the session to its own account until the
	// user accepts the privacy policy. PutSession stores it.
	PolicyAcceptanceRequired bool
}

type principalContextKey struct{}

// WithPrincipal stores p in ctx for downstream handlers and middleware.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFromContext extracts the authenticated Principal from ctx.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalContextKey{}).(Principal)
	return p, ok
}

// NewSessionManager creates the scs SessionManager with Kipu's cookie policy.
func NewSessionManager(sessionStore scs.Store, cookieSecure bool) *scs.SessionManager {
	sm := scs.New()
	sm.Store = sessionStore
	sm.Lifetime = SessionLifetime
	sm.Cookie.Name = SessionCookieName
	sm.Cookie.HttpOnly = true
	sm.Cookie.Path = "/"
	sm.Cookie.SameSite = http.SameSiteLaxMode
	sm.Cookie.Secure = cookieSecure
	sm.ErrorFunc = sessionError
	return sm
}

// sessionError replaces scs's default, which writes the error as it is to the
// standard logger. A store or codec error may quote what a session holds.
func sessionError(w http.ResponseWriter, r *http.Request, _ error) {
	slog.ErrorContext(r.Context(), "session store failed")
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

// PutSession rotates the session token to prevent fixation and stores only the
// tenant and user IDs, the session version, whether the privacy policy is still
// to be accepted, and the trusted device it is bound to, uuid.Nil for none.
// Live role, tenant, and device state are always loaded from Postgres.
func PutSession(ctx context.Context, sm *scs.SessionManager, p Principal, deviceID uuid.UUID) error {
	if err := sm.RenewToken(ctx); err != nil {
		return fmt.Errorf("auth: renew session token: %w", err)
	}
	sm.Put(ctx, sessionKeyTenantID, p.TenantID.String())
	sm.Put(ctx, sessionKeyUserID, p.UserID.String())
	sm.Put(ctx, sessionKeyVersion, int(p.SessionVersion))
	if p.PolicyAcceptanceRequired {
		sm.Put(ctx, sessionKeyPolicyDue, true)
	} else {
		ClearPolicyDue(ctx, sm)
	}
	if deviceID == uuid.Nil {
		UnbindDevice(ctx, sm)
	} else {
		BindDevice(ctx, sm, deviceID)
	}
	return nil
}

// BindDevice binds the active session to a trusted device.
func BindDevice(ctx context.Context, sm *scs.SessionManager, deviceID uuid.UUID) {
	sm.Put(ctx, sessionKeyDeviceID, deviceID.String())
}

// SessionDeviceID returns the trusted device the active session is bound to, or
// uuid.Nil.
func SessionDeviceID(ctx context.Context, sm *scs.SessionManager) uuid.UUID {
	id, err := uuid.Parse(sm.GetString(ctx, sessionKeyDeviceID))
	if err != nil {
		return uuid.Nil
	}
	return id
}

// StoredDeviceID returns the trusted device that the active session is bound to
// in the store now, which another request may have changed since this one read
// it. It returns uuid.Nil when the session is gone or cannot be read.
func StoredDeviceID(ctx context.Context, sm *scs.SessionManager) uuid.UUID {
	// An empty context, so that the store is read again.
	stored, err := sm.Load(context.Background(), sm.Token(ctx))
	if err != nil {
		return uuid.Nil
	}
	return SessionDeviceID(stored, sm)
}

// UnbindDevice keeps the active session but forgets its trusted device.
func UnbindDevice(ctx context.Context, sm *scs.SessionManager) {
	sm.Remove(ctx, sessionKeyDeviceID)
}

// SessionEnded reports whether p's sessions were closed after the active one was
// opened, for example by deactivating the user.
func SessionEnded(ctx context.Context, sm *scs.SessionManager, p Principal) bool {
	return sm.GetInt(ctx, sessionKeyVersion) != int(p.SessionVersion)
}

// SessionIDs extracts the tenant and user IDs stored in the active session.
func SessionIDs(ctx context.Context, sm *scs.SessionManager) (tenantID, userID uuid.UUID, ok bool) {
	tid, err := uuid.Parse(sm.GetString(ctx, sessionKeyTenantID))
	if err != nil || tid == uuid.Nil {
		return uuid.Nil, uuid.Nil, false
	}
	uid, err := uuid.Parse(sm.GetString(ctx, sessionKeyUserID))
	if err != nil || uid == uuid.Nil {
		return uuid.Nil, uuid.Nil, false
	}
	return tid, uid, true
}

// Login verifies email and password, checks that the user is active and the
// tenant is not suspended, and returns the verified Principal. The password is
// verified through gate, outside any transaction, so that slow hashing never
// holds a database connection.
func Login(ctx context.Context, db DB, gate *PasswordGate, email, password string) (Principal, error) {
	row, found, err := loginCandidate(ctx, db, email)
	if err != nil {
		return Principal{}, err
	}
	hash := dummyHash
	if found {
		hash = row.PasswordHash
	}

	match, err := gate.Verify(ctx, password, hash)
	if err != nil {
		return Principal{}, fmt.Errorf("auth: verify password: %w", err)
	}
	if !found || !match || !row.IsActive {
		return Principal{}, ErrInvalidCredentials
	}
	if row.TenantStatus != tenantStatusActive {
		return Principal{}, ErrTenantSuspended
	}

	return Principal{
		TenantID: row.TenantID,
		UserID:   row.UserID,
		FullName: row.FullName,
		Role:     row.Role,

		EnabledModules: row.EnabledModules,
		SessionVersion: row.SessionVersion,
	}, nil
}

// loginCandidate loads the user that email identifies. found is false when
// there is none.
func loginCandidate(ctx context.Context, db DB, email string) (row store.GetPrincipalRow, found bool, err error) {
	identity, err := store.New(db).LookupAuthIdentity(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("auth: lookup identity: %w", err)
	}

	err = database.WithTenant(ctx, db, identity.TenantID, func(tx pgx.Tx) error {
		row, err = store.New(tx).GetPrincipal(ctx, store.GetPrincipalParams{
			TenantID: identity.TenantID,
			ID:       identity.UserID,
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("auth: get principal: %w", err)
	}

	return row, true, nil
}

// Load fetches live user and tenant state for an existing session inside
// database.WithTenant, rejecting suspended tenants and inactive users immediately.
// deviceID is the trusted device the session is bound to, or uuid.Nil: once it
// is revoked, the session is rejected with ErrDeviceInvalid. Its expiry is not checked, so that it
// never interrupts a shift.
func Load(ctx context.Context, db DB, tenantID, userID, deviceID uuid.UUID) (Principal, error) {
	if tenantID == uuid.Nil || userID == uuid.Nil {
		return Principal{}, ErrInvalidCredentials
	}

	var p Principal
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).GetPrincipal(ctx, store.GetPrincipalParams{
			TenantID: tenantID,
			ID:       userID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidCredentials
			}
			return fmt.Errorf("auth: load principal: %w", err)
		}
		if row.TenantStatus != tenantStatusActive {
			return ErrTenantSuspended
		}
		if !row.IsActive {
			return ErrInvalidCredentials
		}

		p = Principal{
			TenantID: row.TenantID,
			UserID:   row.UserID,
			FullName: row.FullName,
			Role:     row.Role,

			EnabledModules: row.EnabledModules,
			SessionVersion: row.SessionVersion,
		}
		if deviceID == uuid.Nil {
			return nil
		}

		device, ok, err := getDevice(ctx, tx, tenantID, deviceID)
		if err != nil {
			return err
		}
		if !ok || device.Revoked {
			return ErrDeviceInvalid
		}
		summary := deviceSummary(device)
		p.Device = &summary
		return nil
	})
	if err != nil {
		return Principal{}, err
	}

	return p, nil
}
