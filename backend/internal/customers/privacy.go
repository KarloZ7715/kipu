package customers

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// CurrentCustomerNoticeVersion is the privacy notice a customer authorizes. A
// published file never changes: new wording is a new version.
const CurrentCustomerNoticeVersion = "2026-12-v1"

const maxPrivacyContact = 200

//go:embed notices/*.md
var noticeFiles embed.FS

var currentNotice = mustReadNotice(CurrentCustomerNoticeVersion)

// purposeNames is how the notice names each purpose.
var purposeNames = []struct{ purpose, name string }{
	{PurposeInvoicing, "facturación"},
	{PurposeRequested, "tu solicitud"},
}

func mustReadNotice(version string) string {
	data, err := noticeFiles.ReadFile("notices/" + version + ".md")
	if err != nil {
		panic(fmt.Sprintf("customers: privacy notice %s: %v", version, err))
	}
	return strings.TrimSpace(string(data))
}

// NoticeText is the privacy notice for one purpose, ready to show.
type NoticeText struct {
	Purpose string
	Text    string
}

// Notice is the privacy notice of a business in its current version.
type Notice struct {
	Version      string
	BusinessName string
	// PrivacyContact is nil until the owner sets it, and then there are no texts.
	PrivacyContact *string
	Texts          []NoticeText
}

// PrivacyNotice returns the notice for purpose, or for every purpose when it is
// empty.
func PrivacyNotice(ctx context.Context, db database.Beginner, tenantID uuid.UUID, purpose string) (Notice, error) {
	if purpose != "" && purpose != PurposeInvoicing && purpose != PurposeRequested {
		return Notice{}, &ValidationError{Field: "purpose", Message: "must be invoicing or requested"}
	}
	out := Notice{Version: CurrentCustomerNoticeVersion, Texts: []NoticeText{}}
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var err error
		if out.BusinessName, err = fiscal.BusinessName(ctx, tx, tenantID); err != nil {
			return fmt.Errorf("customers: get business name: %w", err)
		}
		tenant, err := store.New(tx).GetTenant(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("customers: get tenant: %w", err)
		}
		out.PrivacyContact = tenant.PrivacyContact
		return nil
	})
	if err != nil || out.PrivacyContact == nil {
		return out, err
	}
	for _, p := range purposeNames {
		if purpose != "" && purpose != p.purpose {
			continue
		}
		text := strings.NewReplacer(
			"{business_name}", out.BusinessName,
			"{purpose}", p.name,
			"{privacy_contact}", *out.PrivacyContact,
		).Replace(currentNotice)
		out.Texts = append(out.Texts, NoticeText{Purpose: p.purpose, Text: text})
	}
	return out, nil
}

// SetPrivacyContact sets where customers send their requests, such as an email
// or a phone number, and returns it trimmed. Only an owner may call it.
func SetPrivacyContact(ctx context.Context, db database.Beginner, tenantID uuid.UUID, contact string) (string, error) {
	contact = strings.TrimSpace(contact)
	switch {
	case contact == "" || utf8.RuneCountInString(contact) > maxPrivacyContact:
		return "", &ValidationError{Field: "privacy_contact", Message: fmt.Sprintf("must have 1 to %d characters", maxPrivacyContact)}
	case !utf8.ValidString(contact) || strings.ContainsFunc(contact, unicode.IsControl):
		return "", &ValidationError{Field: "privacy_contact", Message: "must not contain control characters"}
	}
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		if err := store.New(tx).SetPrivacyContact(ctx, store.SetPrivacyContactParams{ID: tenantID, PrivacyContact: contact}); err != nil {
			return fmt.Errorf("customers: set privacy contact: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return contact, nil
}

// GetPrivacyContact returns the privacy contact of the business, or nil.
func GetPrivacyContact(ctx context.Context, db database.Beginner, tenantID uuid.UUID) (*string, error) {
	var contact *string
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		tenant, err := store.New(tx).GetTenant(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("customers: get tenant: %w", err)
		}
		contact = tenant.PrivacyContact
		return nil
	})
	return contact, err
}

func requirePrivacyContact(ctx context.Context, q *store.Queries, tenantID uuid.UUID) error {
	tenant, err := q.GetTenant(ctx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("customers: get tenant: %w", err)
	}
	if tenant.PrivacyContact == nil {
		return ErrPrivacyContactRequired
	}
	return nil
}
