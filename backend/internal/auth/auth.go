package auth

import (
	"context"
	"errors"
	"fmt"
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
	return sm
}

// PutSession rotates the session token to prevent fixation and stores only the
// tenant and user IDs and the session version. Live role and tenant status are always loaded from Postgres.
func PutSession(ctx context.Context, sm *scs.SessionManager, p Principal) error {
	if err := sm.RenewToken(ctx); err != nil {
		return fmt.Errorf("auth: renew session token: %w", err)
	}
	sm.Put(ctx, sessionKeyTenantID, p.TenantID.String())
	sm.Put(ctx, sessionKeyUserID, p.UserID.String())
	sm.Put(ctx, sessionKeyVersion, int(p.SessionVersion))
	return nil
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
func Load(ctx context.Context, db DB, tenantID, userID uuid.UUID) (Principal, error) {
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
		return nil
	})
	if err != nil {
		return Principal{}, err
	}

	return p, nil
}
