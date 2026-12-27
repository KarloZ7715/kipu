// Package signup creates new businesses. The operator command uses it today,
// and public registration will reuse it.
package signup

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	mainLocationName = "Sede principal"

	maxOwnerName = 120
	// maxEmail is the limit of the login form.
	maxEmail = 254

	pgUniqueViolation = "23505"
	constraintEmail   = "auth_identities_pkey"
)

// browserEmail is the HTML standard's pattern for email inputs, plus a required
// top-level domain. An owner with any other email could not submit the login.
var browserEmail = regexp.MustCompile(
	"^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?" +
		"(?:[.][a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$",
)

// ErrEmailTaken is returned when the owner's email already belongs to a user of
// any business: one email enters one business.
var ErrEmailTaken = errors.New("signup: email already in use")

// ValidationError reports an owner field that breaks a rule. Fiscal fields
// report a fiscal.ValidationError.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "signup: " + e.Field + ": " + e.Message }

// Input is the data needed to open a business.
type Input struct {
	Fiscal     fiscal.FirstProfile
	OwnerName  string
	OwnerEmail string
}

func (in *Input) normalize() error {
	in.OwnerName = strings.TrimSpace(in.OwnerName)
	switch {
	case in.OwnerName == "":
		return &ValidationError{Field: "owner_name", Message: "must not be blank"}
	case utf8.RuneCountInString(in.OwnerName) > maxOwnerName:
		return &ValidationError{Field: "owner_name", Message: fmt.Sprintf("must have at most %d characters", maxOwnerName)}
	case !utf8.ValidString(in.OwnerName) || strings.ContainsFunc(in.OwnerName, unicode.IsControl):
		return &ValidationError{Field: "owner_name", Message: "must not contain control characters"}
	}

	in.OwnerEmail = strings.TrimSpace(in.OwnerEmail)
	// The API validates emails with ParseAddress, so both rules must accept it.
	_, err := mail.ParseAddress(in.OwnerEmail)
	if err != nil || !browserEmail.MatchString(in.OwnerEmail) || len(in.OwnerEmail) > maxEmail {
		return &ValidationError{Field: "owner_email", Message: "must be a valid email"}
	}
	return nil
}

// Business is a new business with the access its owner uses to set a password.
type Business struct {
	TenantID uuid.UUID
	OwnerID  uuid.UUID
	Setup    auth.PasswordSetup
}

// CreateBusiness creates a business with its first fiscal profile, main
// location, first cash register, and owner. Either everything is created or
// nothing is.
func CreateBusiness(ctx context.Context, db database.Beginner, in Input) (Business, error) {
	return createBusiness(ctx, db, uuid.New(), in)
}

func createBusiness(ctx context.Context, db database.Beginner, tenantID uuid.UUID, in Input) (Business, error) {
	if err := in.normalize(); err != nil {
		return Business{}, err
	}

	business := Business{TenantID: tenantID}
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.CreateTenant(ctx, tenantID); err != nil {
			return fmt.Errorf("signup: create tenant: %w", err)
		}
		if err := fiscal.CreateFirstProfile(ctx, tx, tenantID, in.Fiscal); err != nil {
			return err
		}
		location, err := q.CreateLocation(ctx, store.CreateLocationParams{TenantID: tenantID, Name: mainLocationName})
		if err != nil {
			return fmt.Errorf("signup: create location: %w", err)
		}
		if _, err := cash.CreateFirstRegister(ctx, tx, tenantID, location.ID); err != nil {
			return err
		}
		business.OwnerID, business.Setup, err = auth.CreateUserWithSetup(
			ctx, tx, tenantID, in.OwnerName, auth.RoleOwner, in.OwnerEmail,
		)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == constraintEmail {
			return ErrEmailTaken
		}
		return err
	})
	if err != nil {
		return Business{}, err
	}
	return business, nil
}
