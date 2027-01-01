package auth

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// CurrentUserPolicyVersion is the privacy policy users accept. A published file
// never changes: new wording is a new version.
const CurrentUserPolicyVersion = "2026-12-v1"

const sessionKeyPolicyDue = "policy_due"

// ErrOutdatedPolicy is returned when accepting a version of the privacy policy
// that is no longer the current one.
var ErrOutdatedPolicy = errors.New("auth: the privacy policy version is outdated")

//go:embed policies/*.md
var policyFiles embed.FS

var currentPolicy = mustParsePolicy(CurrentUserPolicyVersion)

// UserPolicy is the privacy policy for the users of a business.
type UserPolicy struct {
	Version       string
	EffectiveDate string
	Title         string
	SummaryPoints []string
	// Body is the full text in Markdown.
	Body string
}

// CurrentUserPolicy returns the policy users have to accept.
func CurrentUserPolicy() UserPolicy {
	p := currentPolicy
	p.SummaryPoints = append([]string(nil), p.SummaryPoints...)
	return p
}

func mustParsePolicy(version string) UserPolicy {
	data, err := policyFiles.ReadFile("policies/" + version + ".md")
	if err == nil {
		var p UserPolicy
		if p, err = parsePolicy(version, string(data)); err == nil {
			return p
		}
	}
	panic(fmt.Sprintf("auth: privacy policy %s: %v", version, err))
}

// parsePolicy reads a policy file: a title, the date it applies from, a summary
// as a list, and the text, under the headings the file uses.
func parsePolicy(version, data string) (UserPolicy, error) {
	const (
		titlePrefix = "# "
		datePrefix  = "Vigente desde: "
		summaryHead = "## Resumen\n"
		textHead    = "## Texto\n"
	)
	head, body, found := strings.Cut(data, textHead)
	if !found {
		return UserPolicy{}, errors.New("no text section")
	}
	head, summary, found := strings.Cut(head, summaryHead)
	if !found {
		return UserPolicy{}, errors.New("no summary section")
	}

	p := UserPolicy{Version: version, Body: strings.TrimSpace(body)}
	for line := range strings.Lines(head) {
		line = strings.TrimSpace(line)
		if title, ok := strings.CutPrefix(line, titlePrefix); ok {
			p.Title = title
		}
		if date, ok := strings.CutPrefix(line, datePrefix); ok {
			p.EffectiveDate = date
		}
	}
	for line := range strings.Lines(summary) {
		if point, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
			p.SummaryPoints = append(p.SummaryPoints, point)
		}
	}
	if _, err := time.Parse(time.DateOnly, p.EffectiveDate); err != nil {
		return UserPolicy{}, errors.New("no effective date")
	}
	if p.Title == "" || p.Body == "" || len(p.SummaryPoints) == 0 {
		return UserPolicy{}, errors.New("title, summary, and text are required")
	}
	return p, nil
}

// HasAcceptedPolicy reports whether a user accepted a version of the policy.
func HasAcceptedPolicy(ctx context.Context, db database.Beginner, tenantID, userID uuid.UUID, version string) (bool, error) {
	var accepted bool
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var err error
		accepted, err = store.New(tx).HasAcceptedPolicy(ctx, store.HasAcceptedPolicyParams{
			TenantID: tenantID, UserID: userID, PolicyVersion: version,
		})
		if err != nil {
			return fmt.Errorf("auth: check policy acceptance: %w", err)
		}
		return nil
	})
	return accepted, err
}

// AcceptPolicy records that p accepted the current policy. Accepting it again
// keeps the first record.
func AcceptPolicy(ctx context.Context, db database.Beginner, p Principal, version string) error {
	if version != CurrentUserPolicyVersion {
		return ErrOutdatedPolicy
	}
	return database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		if err := store.New(tx).CreatePolicyAcceptance(ctx, store.CreatePolicyAcceptanceParams{
			TenantID: p.TenantID, UserID: p.UserID, PolicyVersion: version,
		}); err != nil {
			return fmt.Errorf("auth: record policy acceptance: %w", err)
		}
		return nil
	})
}

// PolicyDue reports whether the active session still has to accept the policy.
func PolicyDue(ctx context.Context, sm *scs.SessionManager) bool {
	return sm.GetBool(ctx, sessionKeyPolicyDue)
}

// ClearPolicyDue lets the active session through after its user accepted.
func ClearPolicyDue(ctx context.Context, sm *scs.SessionManager) {
	sm.Remove(ctx, sessionKeyPolicyDue)
}
