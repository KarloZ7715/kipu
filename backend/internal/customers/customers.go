// Package customers manages the buyers a business identifies and what Ley 1581
// lets them ask for: authorization, correction, a copy, and suppression.
//
// Errors never hold personal data: they end up in logs.
package customers

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// Bases on which a business may hold the data of a customer.
const (
	BasisConsent         = "consent"
	BasisLegalObligation = "legal_obligation"
)

// Purposes a customer can be recorded for. The database also knows "credit",
// which has no privacy notice yet.
const (
	PurposeInvoicing = "invoicing"
	PurposeRequested = "requested"
)

// Kinds of customer_data_events.
const (
	eventAuthorized = "authorized"
	eventLegalBasis = "legal_basis"
	eventCorrected  = "corrected"
	eventExported   = "exported"
	eventSuppressed = "suppressed"
)

const (
	maxName        = 200
	maxSearchQuery = 100

	defaultSearchLimit = 20
	maxSearchLimit     = 100

	documentNIT = "nit"

	pgUniqueViolation = "23505"
	constraintKey     = "customers_document_key"
)

// documentTypes are the accepted ones. A tarjeta de identidad is not: it
// identifies a minor.
var documentTypes = []string{"cc", "ce", documentNIT, "passport", "pep", "ppt"}

var (
	documentNumber = regexp.MustCompile(`^[A-Z0-9]{3,20}$`)
	// checkDigit is the DV written after a NIT.
	checkDigit = regexp.MustCompile(`-[0-9]$`)
)

var (
	// ErrNotFound is returned for a customer that does not exist in the tenant
	// or was suppressed.
	ErrNotFound = errors.New("customers: customer not found")
	// ErrDuplicateDocument is returned when another customer has the document.
	ErrDuplicateDocument = errors.New("customers: a customer already has that document")
	// ErrPrivacyContactRequired is returned when recording a customer before the
	// business says where they can send their requests.
	ErrPrivacyContactRequired = errors.New("customers: the privacy contact of the business is not set")
	// ErrOutdatedNotice is returned when the customer authorized a version of the
	// privacy notice that is no longer the current one.
	ErrOutdatedNotice = errors.New("customers: the privacy notice version is outdated")
	// ErrHasBalance is returned when suppressing a customer who owes money.
	ErrHasBalance = errors.New("customers: the customer has an unpaid balance")
)

// ValidationError reports an input field that breaks a rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "customers: " + e.Field + ": " + e.Message }

// Identity is what identifies a customer at the counter. It says whether there
// is an email without giving it.
type Identity struct {
	ID             uuid.UUID
	DocumentType   string
	DocumentNumber string
	Name           string
	HasEmail       bool
	DataBasis      string
	DataPurpose    string
	ConsentAt      *time.Time
}

// Summary is an Identity with every purpose recorded for the customer.
type Summary struct {
	Identity
	Purposes []string
}

// Event is one entry of the history of what was done with a customer's data.
type Event struct {
	ID            uuid.UUID
	Kind          string
	DataBasis     *string
	DataPurpose   *string
	PolicyVersion *string
	// ChangedFields names the corrected fields, never their values.
	ChangedFields []string
	Reason        *string
	CreatedByName string
	CreatedAt     time.Time
}

// Profile is everything the business holds about a customer.
type Profile struct {
	Summary
	Email                *string
	ConsentPolicyVersion *string
	CreatedAt            time.Time
	UpdatedAt            time.Time
	SaleCount            int64
	// History is newest first.
	History []Event
}

// Authorization is why the business may hold a customer's data. PolicyVersion is
// the version of the privacy notice the customer saw, and only goes with
// consent.
type Authorization struct {
	DataBasis     string
	DataPurpose   string
	PolicyVersion string
}

func (a Authorization) validate() error {
	switch a.DataBasis {
	case BasisConsent:
		if a.DataPurpose != PurposeInvoicing && a.DataPurpose != PurposeRequested {
			return &ValidationError{Field: "data_purpose", Message: "must be invoicing or requested"}
		}
		if a.PolicyVersion != CurrentCustomerNoticeVersion {
			return ErrOutdatedNotice
		}
	case BasisLegalObligation:
		if a.DataPurpose != PurposeInvoicing {
			return &ValidationError{Field: "data_purpose", Message: "a legal obligation only covers invoicing"}
		}
		if a.PolicyVersion != "" {
			return &ValidationError{Field: "policy_version", Message: "only goes with consent"}
		}
	default:
		return &ValidationError{Field: "data_basis", Message: "must be consent or legal_obligation"}
	}
	return nil
}

// consent returns the evidence columns of customers: both nil without consent.
func (a Authorization) consent(recordedBy uuid.UUID) (version *string, by *uuid.UUID) {
	if a.DataBasis != BasisConsent {
		return nil, nil
	}
	return &a.PolicyVersion, &recordedBy
}

func (a Authorization) event(tenantID, customerID, userID uuid.UUID) store.CreateCustomerDataEventParams {
	kind := eventAuthorized
	if a.DataBasis == BasisLegalObligation {
		kind = eventLegalBasis
	}
	version, _ := a.consent(userID)
	return store.CreateCustomerDataEventParams{
		TenantID: tenantID, CustomerID: customerID, Kind: kind, CreatedBy: userID,
		DataBasis: &a.DataBasis, DataPurpose: &a.DataPurpose, PolicyVersion: version,
	}
}

// NormalizeDocument returns a document number as it is stored: in uppercase,
// without separators, and without the check digit of a NIT.
func NormalizeDocument(docType, number string) (string, error) {
	if !slices.Contains(documentTypes, docType) {
		return "", &ValidationError{Field: "document_type", Message: "must be one of: " + strings.Join(documentTypes, ", ")}
	}
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, number)
	if docType == documentNIT {
		s = checkDigit.ReplaceAllString(s, "")
	}
	s = strings.NewReplacer(".", "", "-", "").Replace(s)
	if !documentNumber.MatchString(s) {
		return "", &ValidationError{Field: "document_number", Message: "must have 3 to 20 letters and digits"}
	}
	return s, nil
}

func normalizeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	switch {
	case name == "":
		return "", &ValidationError{Field: "name", Message: "must not be blank"}
	case utf8.RuneCountInString(name) > maxName:
		return "", &ValidationError{Field: "name", Message: fmt.Sprintf("must have at most %d characters", maxName)}
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		return "", &ValidationError{Field: "name", Message: "must not contain control characters"}
	}
	return name, nil
}

// normalizeEmail returns nil for no email or a blank one.
func normalizeEmail(raw *string) (*string, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	email, err := auth.NormalizeEmail(*raw)
	if err != nil {
		return nil, &ValidationError{Field: "email", Message: err.Error()}
	}
	return &email, nil
}

func identity(c store.Customer) Identity {
	return Identity{
		ID: c.ID, DocumentType: deref(c.DocumentType), DocumentNumber: deref(c.DocumentNumber),
		Name: deref(c.Name), HasEmail: c.Email != nil,
		DataBasis: c.DataBasis, DataPurpose: c.DataPurpose, ConsentAt: c.ConsentAt,
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// summary adds the purposes of every authorization to the current one.
func summary(ctx context.Context, q *store.Queries, c store.Customer) (Summary, error) {
	purposes, err := q.ListCustomerPurposes(ctx, store.ListCustomerPurposesParams{TenantID: c.TenantID, CustomerID: c.ID})
	if err != nil {
		return Summary{}, fmt.Errorf("customers: list purposes: %w", err)
	}
	if !slices.Contains(purposes, c.DataPurpose) {
		purposes = append(purposes, c.DataPurpose)
		slices.Sort(purposes)
	}
	return Summary{Identity: identity(c), Purposes: purposes}, nil
}

// lock returns an active customer after locking it with lockQuery.
func lock(c store.Customer, err error) (store.Customer, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Customer{}, ErrNotFound
	}
	if err != nil {
		return store.Customer{}, fmt.Errorf("customers: lock customer: %w", err)
	}
	return c, nil
}

// LookupByDocument returns the active customer with a document.
func LookupByDocument(ctx context.Context, db database.Beginner, tenantID uuid.UUID, docType, number string) (Summary, error) {
	number, err := NormalizeDocument(docType, number)
	if err != nil {
		return Summary{}, err
	}
	var out Summary
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		c, err := q.GetCustomerByDocument(ctx, store.GetCustomerByDocumentParams{
			TenantID: tenantID, DocumentType: &docType, DocumentNumber: &number,
		})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && c.SuppressedAt != nil {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("customers: find by document: %w", err)
		}
		out, err = summary(ctx, q, c)
		return err
	})
	return out, err
}

// CreateInput holds the data of a new customer: only what an electronic invoice
// requires (Resolución DIAN 202), with an optional email.
type CreateInput struct {
	DocumentType   string
	DocumentNumber string
	Name           string
	Email          *string
	Authorization  Authorization
}

// CreateCustomer records a customer with their authorization. The business must
// have a privacy contact.
func CreateCustomer(ctx context.Context, db database.Beginner, p auth.Principal, in CreateInput) (Summary, error) {
	number, err := NormalizeDocument(in.DocumentType, in.DocumentNumber)
	if err != nil {
		return Summary{}, err
	}
	name, err := normalizeName(in.Name)
	if err != nil {
		return Summary{}, err
	}
	email, err := normalizeEmail(in.Email)
	if err != nil {
		return Summary{}, err
	}
	if err := in.Authorization.validate(); err != nil {
		return Summary{}, err
	}

	var out Summary
	err = database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := requirePrivacyContact(ctx, q, p.TenantID); err != nil {
			return err
		}
		version, recordedBy := in.Authorization.consent(p.UserID)
		var consentAt *time.Time
		if version != nil {
			now := time.Now()
			consentAt = &now
		}
		c, err := q.CreateCustomer(ctx, store.CreateCustomerParams{
			TenantID: p.TenantID, DocumentType: &in.DocumentType, DocumentNumber: &number,
			Name: &name, Email: email,
			DataBasis: in.Authorization.DataBasis, DataPurpose: in.Authorization.DataPurpose,
			ConsentAt: consentAt, ConsentPolicyVersion: version, ConsentRecordedBy: recordedBy,
			CreatedBy: p.UserID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDuplicateDocument
		}
		if err != nil {
			return fmt.Errorf("customers: create: %w", err)
		}
		if err := q.CreateCustomerDataEvent(ctx, in.Authorization.event(p.TenantID, c.ID, p.UserID)); err != nil {
			return fmt.Errorf("customers: record authorization: %w", err)
		}
		out, err = summary(ctx, q, c)
		return err
	})
	return out, err
}

// RecordAuthorization records a new purpose, or a new version of the notice, for
// an active customer.
func RecordAuthorization(ctx context.Context, db database.Beginner, p auth.Principal, customerID uuid.UUID, a Authorization) (Summary, error) {
	if err := a.validate(); err != nil {
		return Summary{}, err
	}
	var out Summary
	err := database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := lock(q.LockCustomer(ctx, store.LockCustomerParams{TenantID: p.TenantID, ID: customerID})); err != nil {
			return err
		}
		if err := requirePrivacyContact(ctx, q, p.TenantID); err != nil {
			return err
		}
		version, recordedBy := a.consent(p.UserID)
		c, err := q.UpdateCustomerBasis(ctx, store.UpdateCustomerBasisParams{
			TenantID: p.TenantID, ID: customerID, DataBasis: a.DataBasis, DataPurpose: a.DataPurpose,
			ConsentPolicyVersion: version, ConsentRecordedBy: recordedBy,
		})
		if err != nil {
			return fmt.Errorf("customers: update basis: %w", err)
		}
		if err := q.CreateCustomerDataEvent(ctx, a.event(p.TenantID, customerID, p.UserID)); err != nil {
			return fmt.Errorf("customers: record authorization: %w", err)
		}
		out, err = summary(ctx, q, c)
		return err
	})
	return out, err
}

// SearchInput is a page of the search. An empty Query lists every customer.
type SearchInput struct {
	Query  string
	Limit  int32
	Offset int32
}

// SearchPage is a page of customers with the number that match.
type SearchPage struct {
	Items []Identity
	Total int64
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// searchPatterns splits a query into one LIKE pattern per word of a name, which
// ignores accents, and one for a document, or nil when it cannot be one.
func searchPatterns(query string) (names []string, document *string) {
	words := strings.Fields(query)
	names = make([]string, len(words))
	for i, w := range words {
		names[i] = "%" + likeEscaper.Replace(w) + "%"
	}
	number := strings.ToUpper(strings.Join(words, ""))
	number = strings.NewReplacer(".", "", "-", "").Replace(checkDigit.ReplaceAllString(number, ""))
	if number != "" {
		pattern := "%" + likeEscaper.Replace(number) + "%"
		document = &pattern
	}
	return names, document
}

// SearchCustomers returns the active customers whose name or document match.
func SearchCustomers(ctx context.Context, db database.Beginner, tenantID uuid.UUID, in SearchInput) (SearchPage, error) {
	if in.Limit == 0 {
		in.Limit = defaultSearchLimit
	}
	switch {
	case utf8.RuneCountInString(in.Query) > maxSearchQuery || !utf8.ValidString(in.Query) || strings.ContainsRune(in.Query, 0):
		return SearchPage{}, &ValidationError{Field: "q", Message: fmt.Sprintf("must be text of at most %d characters", maxSearchQuery)}
	case in.Limit < 0 || in.Limit > maxSearchLimit:
		return SearchPage{}, &ValidationError{Field: "limit", Message: fmt.Sprintf("must be between 1 and %d", maxSearchLimit)}
	case in.Offset < 0:
		return SearchPage{}, &ValidationError{Field: "offset", Message: "must be non-negative"}
	}
	names, document := searchPatterns(in.Query)

	var page SearchPage
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountCustomers(ctx, store.CountCustomersParams{
			TenantID: tenantID, NamePatterns: names, DocumentPattern: document,
		})
		if err != nil {
			return fmt.Errorf("customers: count: %w", err)
		}
		rows, err := q.SearchCustomers(ctx, store.SearchCustomersParams{
			TenantID: tenantID, NamePatterns: names, DocumentPattern: document,
			PageLimit: in.Limit, PageOffset: in.Offset,
		})
		if err != nil {
			return fmt.Errorf("customers: search: %w", err)
		}
		page = SearchPage{Items: make([]Identity, len(rows)), Total: total}
		for i, c := range rows {
			page.Items[i] = identity(c)
		}
		return nil
	})
	return page, err
}

// GetCustomer returns the profile of an active customer.
func GetCustomer(ctx context.Context, db database.Beginner, tenantID, customerID uuid.UUID) (Profile, error) {
	var out Profile
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		c, err := q.GetActiveCustomer(ctx, store.GetActiveCustomerParams{TenantID: tenantID, ID: customerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("customers: get: %w", err)
		}
		out, err = profile(ctx, q, c)
		return err
	})
	return out, err
}

func profile(ctx context.Context, q *store.Queries, c store.Customer) (Profile, error) {
	s, err := summary(ctx, q, c)
	if err != nil {
		return Profile{}, err
	}
	sales, err := q.CountCustomerSales(ctx, store.CountCustomerSalesParams{TenantID: c.TenantID, CustomerID: c.ID})
	if err != nil {
		return Profile{}, fmt.Errorf("customers: count sales: %w", err)
	}
	history, err := listEvents(ctx, q, c.TenantID, c.ID)
	if err != nil {
		return Profile{}, err
	}
	return Profile{
		Summary: s, Email: c.Email, ConsentPolicyVersion: c.ConsentPolicyVersion,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, SaleCount: sales, History: history,
	}, nil
}

func listEvents(ctx context.Context, q *store.Queries, tenantID, customerID uuid.UUID) ([]Event, error) {
	rows, err := q.ListCustomerDataEvents(ctx, store.ListCustomerDataEventsParams{TenantID: tenantID, CustomerID: customerID})
	if err != nil {
		return nil, fmt.Errorf("customers: list data events: %w", err)
	}
	events := make([]Event, len(rows))
	for i, r := range rows {
		events[i] = Event{
			ID: r.ID, Kind: r.Kind, DataBasis: r.DataBasis, DataPurpose: r.DataPurpose,
			PolicyVersion: r.PolicyVersion, ChangedFields: r.ChangedFields, Reason: r.Reason,
			CreatedByName: r.CreatedByName, CreatedAt: r.CreatedAt,
		}
	}
	return events, nil
}

// UpdateInput holds the corrections a customer asked for. Nil fields stay as
// they are, and an empty Email removes it.
type UpdateInput struct {
	DocumentType   *string
	DocumentNumber *string
	Name           *string
	Email          *string
}

// correct returns c with the corrections, and the names of the fields that
// change.
func (in UpdateInput) correct(c store.Customer) (store.UpdateCustomerIdentityParams, []string, error) {
	oldType, oldNumber, oldName := deref(c.DocumentType), deref(c.DocumentNumber), deref(c.Name)
	docType, number, name, email := oldType, oldNumber, oldName, c.Email
	var err error
	if in.DocumentType != nil {
		docType = *in.DocumentType
	}
	if in.DocumentNumber != nil {
		number = *in.DocumentNumber
	}
	if in.DocumentType != nil || in.DocumentNumber != nil {
		if number, err = NormalizeDocument(docType, number); err != nil {
			return store.UpdateCustomerIdentityParams{}, nil, err
		}
	}
	if in.Name != nil {
		if name, err = normalizeName(*in.Name); err != nil {
			return store.UpdateCustomerIdentityParams{}, nil, err
		}
	}
	if in.Email != nil {
		if email, err = normalizeEmail(in.Email); err != nil {
			return store.UpdateCustomerIdentityParams{}, nil, err
		}
	}

	var changed []string
	if docType != oldType {
		changed = append(changed, "document_type")
	}
	if number != oldNumber {
		changed = append(changed, "document_number")
	}
	if name != oldName {
		changed = append(changed, "name")
	}
	if deref(email) != deref(c.Email) {
		changed = append(changed, "email")
	}
	return store.UpdateCustomerIdentityParams{
		TenantID: c.TenantID, ID: c.ID,
		DocumentType: &docType, DocumentNumber: &number, Name: &name, Email: email,
	}, changed, nil
}

// UpdateCustomer corrects an active customer. Past sales keep the buyer their
// receipts printed.
func UpdateCustomer(ctx context.Context, db database.Beginner, p auth.Principal, customerID uuid.UUID, in UpdateInput) (Profile, error) {
	var out Profile
	err := database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		c, err := lock(q.LockCustomer(ctx, store.LockCustomerParams{TenantID: p.TenantID, ID: customerID}))
		if err != nil {
			return err
		}
		params, changed, err := in.correct(c)
		if err != nil {
			return err
		}
		if len(changed) > 0 {
			if c, err = update(ctx, q, params); err != nil {
				return err
			}
			if err := q.CreateCustomerDataEvent(ctx, store.CreateCustomerDataEventParams{
				TenantID: p.TenantID, CustomerID: customerID, Kind: eventCorrected,
				ChangedFields: changed, CreatedBy: p.UserID,
			}); err != nil {
				return fmt.Errorf("customers: record correction: %w", err)
			}
		}
		out, err = profile(ctx, q, c)
		return err
	})
	return out, err
}

func update(ctx context.Context, q *store.Queries, params store.UpdateCustomerIdentityParams) (store.Customer, error) {
	// Checked first because a unique violation would write the document to the
	// database server log.
	other, err := q.GetCustomerByDocument(ctx, store.GetCustomerByDocumentParams{
		TenantID: params.TenantID, DocumentType: params.DocumentType, DocumentNumber: params.DocumentNumber,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return store.Customer{}, fmt.Errorf("customers: find by document: %w", err)
	case other.ID != params.ID:
		return store.Customer{}, ErrDuplicateDocument
	}

	c, err := q.UpdateCustomerIdentity(ctx, params)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == constraintKey {
		return store.Customer{}, ErrDuplicateDocument
	}
	if err != nil {
		return store.Customer{}, fmt.Errorf("customers: update: %w", err)
	}
	return c, nil
}
