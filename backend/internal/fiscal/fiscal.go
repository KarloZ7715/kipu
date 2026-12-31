// Package fiscal resolves a tenant's fiscal situation on a given date.
package fiscal

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// ErrNoProfile is returned when a tenant has no fiscal profile at all.
var ErrNoProfile = errors.New("fiscal: tenant has no fiscal profile")

// colombiaTZ is America/Bogota, which has no daylight saving time.
var colombiaTZ = time.FixedZone("COT", -5*3600)

// DateOf returns the calendar date in Colombia at the given instant. Do not
// use it for values that are already dates, such as purchased_on: midnight UTC
// is still the previous day in Colombia.
func DateOf(instant time.Time) pgtype.Date {
	y, m, d := instant.In(colombiaTZ).Date()
	return pgtype.Date{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC), Valid: true}
}

// BusinessName returns the legal name of tenantID today. tx must come from
// database.WithTenant.
func BusinessName(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (string, error) {
	profile, err := ProfileOn(ctx, tx, tenantID, DateOf(time.Now()))
	if err != nil {
		return "", err
	}
	return profile.LegalName, nil
}

// ProfileOn returns the fiscal profile of tenantID in force on date, which is
// the only way purchases, sales, and fiscal documents should resolve it. Dates
// before the first profile get the first one. tx must come from
// database.WithTenant.
func ProfileOn(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, date pgtype.Date) (store.TenantFiscalProfile, error) {
	if !date.Valid || date.InfinityModifier != pgtype.Finite {
		return store.TenantFiscalProfile{}, errors.New("fiscal: a finite date is required")
	}

	profile, err := store.New(tx).GetFiscalProfileOn(ctx, store.GetFiscalProfileOnParams{TenantID: tenantID, OnDate: date})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.TenantFiscalProfile{}, ErrNoProfile
	}
	if err != nil {
		return store.TenantFiscalProfile{}, fmt.Errorf("fiscal: load profile: %w", err)
	}
	return profile, nil
}
