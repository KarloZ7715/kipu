package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const suppressCustomerSQL = `UPDATE customers
SET document_type = NULL, document_number = NULL, name = NULL, email = NULL, phone = NULL, address = NULL,
    suppressed_at = now()
WHERE tenant_id = $1 AND id = $2`

// customerParams returns a buyer who consented to the data treatment.
func customerParams(owner seededUser, document string) store.CreateCustomerParams {
	return store.CreateCustomerParams{
		TenantID:             owner.tenantID,
		DocumentType:         ptr("cc"),
		DocumentNumber:       &document,
		Name:                 ptr("Test Buyer"),
		Email:                ptr("buyer@example.com"),
		DataBasis:            "consent",
		DataPurpose:          "credit",
		ConsentAt:            ptr(time.Now()),
		ConsentPolicyVersion: ptr("2026-01"),
		ConsentRecordedBy:    &owner.userID,
		CreatedBy:            owner.userID,
	}
}

// seedCustomer adds one customer to owner's tenant and leaves the transaction
// scoped to it.
func seedCustomer(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	customer, err := store.New(tx).CreateCustomer(ctx, customerParams(owner, "1012345678"))
	if err != nil {
		t.Fatalf("create customer: %v", err)
	}
	owner.customerID = customer.ID
	return owner
}

func TestCustomerConstraints(t *testing.T) {
	pool := appPool(t)

	withoutConsent := func(p *store.CreateCustomerParams) {
		p.ConsentAt, p.ConsentPolicyVersion, p.ConsentRecordedBy = nil, nil, nil
	}
	tests := []struct {
		name   string
		mutate func(p *store.CreateCustomerParams)
		ok     bool
	}{
		{"legal obligation", func(p *store.CreateCustomerParams) {
			withoutConsent(p)
			p.DataBasis, p.DataPurpose = "legal_obligation", "invoicing"
		}, true},
		{"legal obligation for credit", func(p *store.CreateCustomerParams) {
			withoutConsent(p)
			p.DataBasis = "legal_obligation"
		}, false},
		{"legal obligation with consent", func(p *store.CreateCustomerParams) {
			p.DataBasis, p.DataPurpose = "legal_obligation", "invoicing"
		}, false},
		{"consent without evidence", withoutConsent, false},
		{"consent without who recorded it", func(p *store.CreateCustomerParams) { p.ConsentRecordedBy = nil }, false},
		{"unknown basis", func(p *store.CreateCustomerParams) { p.DataBasis = "interest" }, false},
		{"blank purpose", func(p *store.CreateCustomerParams) { p.DataPurpose = " " }, false},
		{"unknown purpose", func(p *store.CreateCustomerParams) { p.DataPurpose = "marketing" }, false},
		{"a minor's document", func(p *store.CreateCustomerParams) { p.DocumentType = ptr("ti") }, false},
		{"without a document", func(p *store.CreateCustomerParams) { p.DocumentType, p.DocumentNumber = nil, nil }, false},
		{"without a name", func(p *store.CreateCustomerParams) { p.Name = nil }, false},
		{"document with separators", func(p *store.CreateCustomerParams) { p.DocumentNumber = ptr("1.012.345") }, false},
		{"unknown document type", func(p *store.CreateCustomerParams) { p.DocumentType = ptr("dni") }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedInventoryOwner(ctx, t, tx, "customer")
				params := customerParams(owner, "1098765432")
				tt.mutate(&params)

				_, err := store.New(tx).CreateCustomer(ctx, params)
				requireAccepted(t, err, tt.ok)
			})
		})
	}

	t.Run("repeated document", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedCustomer(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "customer"))

			// No error from the database, which would log the document.
			if _, err := store.New(tx).CreateCustomer(ctx, customerParams(owner, "1012345678")); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("CreateCustomer(repeated) error = %v, want pgx.ErrNoRows", err)
			}
		})
	})
}

// Suppressing clears the identity and keeps the row that sales point at.
func TestSuppressedCustomerKeepsItsSalesAndCannotBuy(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedCustomer(ctx, t, tx, seedCheckout(ctx, t, tx, "suppressed"))
		q := store.New(tx)
		key := store.LockCustomerForSaleParams{TenantID: owner.tenantID, ID: owner.customerID}
		if _, err := q.LockCustomerForSale(ctx, key); err != nil {
			t.Fatalf("LockCustomerForSale() error = %v", err)
		}
		draft := basicSale(owner)
		draft.sale.CustomerID = &owner.customerID
		requireSale(ctx, t, tx, draft, "")

		if _, err := tx.Exec(ctx, suppressCustomerSQL, owner.tenantID, owner.customerID); err != nil {
			t.Fatalf("suppress customer: %v", err)
		}
		if _, err := q.LockCustomerForSale(ctx, key); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("LockCustomerForSale(suppressed) error = %v, want pgx.ErrNoRows", err)
		}
		if _, err := q.GetCustomerByDocument(ctx, store.GetCustomerByDocumentParams{
			TenantID: owner.tenantID, DocumentType: ptr("cc"), DocumentNumber: ptr("1012345678"),
		}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("GetCustomerByDocument(suppressed) error = %v, want pgx.ErrNoRows", err)
		}
		sale, err := q.GetSale(ctx, store.GetSaleParams{TenantID: owner.tenantID, ID: draft.sale.ID})
		if err != nil || sale.CustomerID == nil || *sale.CustomerID != owner.customerID {
			t.Errorf("GetSale() customer = %v, %v; want %s", sale.CustomerID, err, owner.customerID)
		}

		// The database rejects it even if the caller skips LockCustomerForSale.
		if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL DEFERRED"); err != nil {
			t.Fatalf("defer constraints: %v", err)
		}
		params := saleParams(owner)
		params.CustomerID = &owner.customerID
		_, err = q.CreateSale(ctx, params)
		requireConstraint(t, err, "customers_suppressed_is_final")
	})
}

func TestPartialSuppressionIsRejected(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedCustomer(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "customer"))

		_, err := tx.Exec(ctx, "UPDATE customers SET suppressed_at = now() WHERE tenant_id = $1", owner.tenantID)
		requireConstraint(t, err, "customers_identified_or_suppressed")
	})
}

func TestSuppressedCustomerNeverChanges(t *testing.T) {
	pool := appPool(t)

	for _, set := range []string{
		"document_type = 'cc', document_number = '1012345678', name = 'Back', suppressed_at = NULL",
		"name = 'Back'",
		"suppressed_at = suppressed_at + interval '1 day'",
		"data_purpose = 'Marketing'",
	} {
		t.Run(set, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedCustomer(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "customer"))
				if _, err := tx.Exec(ctx, suppressCustomerSQL, owner.tenantID, owner.customerID); err != nil {
					t.Fatalf("suppress customer: %v", err)
				}

				_, err := tx.Exec(ctx, "UPDATE customers SET "+set+" WHERE tenant_id = $1 AND id = $2",
					owner.tenantID, owner.customerID)
				requireConstraint(t, err, "customers_suppressed_is_final")
			})
		})
	}
}

// This test commits, so it leaves one test tenant in the database.
func TestSaleWaitsForASuppressionInProgress(t *testing.T) {
	pool := appPool(t)
	ctx := t.Context()
	setup := beginAs(ctx, t, pool, uuid.Nil)
	owner := seedCustomer(ctx, t, setup, seedCheckout(ctx, t, setup, "suppressing"))
	if err := setup.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	suppressing, selling := beginAs(ctx, t, pool, owner.tenantID), beginAs(ctx, t, pool, owner.tenantID)
	if _, err := suppressing.Exec(ctx, suppressCustomerSQL, owner.tenantID, owner.customerID); err != nil {
		t.Fatalf("suppress customer: %v", err)
	}
	params := saleParams(owner)
	params.CustomerID = &owner.customerID
	err := waitsForCommit(ctx, t, suppressing, func() error {
		_, err := store.New(selling).CreateSale(ctx, params)
		return err
	})
	requireConstraint(t, err, "customers_suppressed_is_final")
}

func TestCustomerPrivileges(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		"DELETE FROM customers WHERE tenant_id = $1",
		"UPDATE customers SET created_by = gen_random_uuid() WHERE tenant_id = $1",
		"UPDATE customers SET created_at = now() WHERE tenant_id = $1",
	} {
		t.Run(sql, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedCustomer(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "customer"))

				_, err := tx.Exec(ctx, sql, owner.tenantID)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}
}
