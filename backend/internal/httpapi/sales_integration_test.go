package httpapi

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func TestSalesHTTPRolesCostHidingPINSwitchAndApproval(t *testing.T) {
	dbURL := os.Getenv("KIPU_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}

	ctx := t.Context()
	pool, err := database.NewPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	const password = "SalesHTTPTestPassword123!"
	pwHash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	const supervisorPIN = "246813"
	supPINHash, err := auth.HashPassword(supervisorPIN)
	if err != nil {
		t.Fatalf("hash supervisor pin: %v", err)
	}
	const cashierBPIN = "1357"
	cashierBPINHash, err := auth.HashPassword(cashierBPIN)
	if err != nil {
		t.Fatalf("hash cashier pin: %v", err)
	}

	// Seed Tenant A via signup.CreateBusiness (starts with fiscal profile, location, register, owner).
	docA := fmt.Sprintf("90%07d", uuid.New().ID()%9_000_000+1_000_000)
	dvA, _ := fiscal.CheckDigit(docA)
	emailOwnerA := fmt.Sprintf("owner-a-%s@example.com", uuid.New().String()[:8])
	bizA, err := signup.CreateBusiness(ctx, pool, signup.Input{
		Fiscal: fiscal.FirstProfile{
			DocumentType:      "nit",
			DocumentNumber:    docA,
			VerificationDigit: &dvA,
			LegalName:         "Sales HTTP A SAS",
			TaxRegime:         "responsable_iva",
		},
		OwnerName:  "Owner A",
		OwnerEmail: emailOwnerA,
	})
	if err != nil {
		t.Fatalf("CreateBusiness A: %v", err)
	}

	// Seed Tenant B for cross-tenant isolation check.
	docB := fmt.Sprintf("90%07d", uuid.New().ID()%9_000_000+1_000_000)
	dvB, _ := fiscal.CheckDigit(docB)
	emailOwnerB := fmt.Sprintf("owner-b-%s@example.com", uuid.New().String()[:8])
	bizB, err := signup.CreateBusiness(ctx, pool, signup.Input{
		Fiscal: fiscal.FirstProfile{
			DocumentType:      "nit",
			DocumentNumber:    docB,
			VerificationDigit: &dvB,
			LegalName:         "Sales HTTP B SAS",
			TaxRegime:         "no_responsable",
		},
		OwnerName:  "Owner B",
		OwnerEmail: emailOwnerB,
	})
	if err != nil {
		t.Fatalf("CreateBusiness B: %v", err)
	}

	regsA, err := cash.ListRegisters(ctx, pool, bizA.TenantID)
	if err != nil || len(regsA) == 0 {
		t.Fatalf("ListRegisters A: regs=%+v err=%v", regsA, err)
	}
	locationAID := regsA[0].LocationID
	registerAID := regsA[0].ID

	var (
		adminID     uuid.UUID
		cashierAID  uuid.UUID
		cashierBID  uuid.UUID
		warehouseID uuid.UUID
		presID      uuid.UUID
		sessionID   uuid.UUID
	)
	emailAdmin := fmt.Sprintf("admin-a-%s@example.com", uuid.New().String()[:8])
	emailCashierA := fmt.Sprintf("cashier-a-%s@example.com", uuid.New().String()[:8])
	emailWarehouse := fmt.Sprintf("wh-a-%s@example.com", uuid.New().String()[:8])

	// Set passwords, PINs, create additional users, product, and opening stock.
	if err := database.WithTenant(ctx, pool, bizA.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2, pin_hash = $3 WHERE tenant_id = $1 AND id = $4`,
			bizA.TenantID, pwHash, supPINHash, bizA.OwnerID); err != nil {
			return err
		}
		createUserWithEmail := func(name, role, email string, pinHash *string) (uuid.UUID, error) {
			u, err := q.CreateUser(ctx, store.CreateUserParams{
				TenantID:     bizA.TenantID,
				FullName:     name,
				Role:         role,
				PasswordHash: pwHash,
			})
			if err != nil {
				return uuid.Nil, err
			}
			if pinHash != nil {
				if err := q.SetUserPIN(ctx, store.SetUserPINParams{
					PinHash: pinHash, TenantID: bizA.TenantID, ID: u.ID,
				}); err != nil {
					return uuid.Nil, err
				}
			}
			if email != "" {
				if err := q.CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
					Email: email, TenantID: bizA.TenantID, UserID: u.ID,
				}); err != nil {
					return uuid.Nil, err
				}
			}
			return u.ID, nil
		}
		var err error
		if adminID, err = createUserWithEmail("Admin A", auth.RoleAdmin, emailAdmin, &supPINHash); err != nil {
			return err
		}
		if cashierAID, err = createUserWithEmail("Cashier A", auth.RoleCashier, emailCashierA, nil); err != nil {
			return err
		}
		if cashierBID, err = createUserWithEmail("Cashier B", auth.RoleCashier, "", &cashierBPINHash); err != nil {
			return err
		}
		if warehouseID, err = createUserWithEmail("Warehouse A", auth.RoleWarehouse, emailWarehouse, nil); err != nil {
			return err
		}
		_ = warehouseID

		prod, err := q.CreateProduct(ctx, store.CreateProductParams{
			TenantID: bizA.TenantID,
			Name:     "Jugo",
			BaseUnit: "unit",
			MinStock: pgtype.Numeric{Int: big.NewInt(0), Exp: -3, Valid: true},
		})
		if err != nil {
			return err
		}
		pres, err := q.CreatePresentation(ctx, store.CreatePresentationParams{
			TenantID:         bizA.TenantID,
			ProductID:        prod.ID,
			Name:             "Botella",
			ConversionFactor: pgtype.Numeric{Int: big.NewInt(1000), Exp: -3, Valid: true},
			SalePriceCents:   200_000,
			PriceIncludesTax: true,
			TaxType:          "excluido",
			TaxRate:          pgtype.Numeric{Int: big.NewInt(0), Exp: -2, Valid: true},
		})
		if err != nil {
			return err
		}
		presID = pres.ID

		ownerCtx := auth.WithPrincipal(ctx, auth.Principal{TenantID: bizA.TenantID, UserID: bizA.OwnerID, Role: auth.RoleOwner})
		cost := int64(1_000_000_000) // $1,000 COP
		_, err = inventory.ApplyMovements(ownerCtx, tx, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.Movement{{
			LocationID:     locationAID,
			ProductID:      prod.ID,
			Type:           inventory.MovementInitialStock,
			QtyMilli:       50_000,
			UnitCostMicros: &cost,
		}})
		return err
	}); err != nil {
		t.Fatalf("seed tenant A extras: %v", err)
	}

	// Set Tenant B owner password.
	if err := database.WithTenant(ctx, pool, bizB.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE tenant_id = $1 AND id = $3`,
			bizB.TenantID, pwHash, bizB.OwnerID)
		return err
	}); err != nil {
		t.Fatalf("set tenant B password: %v", err)
	}

	// Open cash session on Tenant A.
	ownerCtx := auth.WithPrincipal(ctx, auth.Principal{TenantID: bizA.TenantID, UserID: bizA.OwnerID, Role: auth.RoleOwner})
	reg, err := cash.OpenSession(ownerCtx, pool, registerAID, 0)
	if err != nil || reg.SessionID == nil {
		t.Fatalf("OpenSession: reg=%+v err=%v", reg, err)
	}
	sessionID = *reg.SessionID

	sm := auth.NewSessionManager(scs.New().Store, true)
	handler := New(pool, sm)

	login := func(email string) *http.Cookie {
		rec := httptest.NewRecorder()
		req := jsonRequest(t, http.MethodPost, "/auth/login", map[string]any{"email": email, "password": password}, nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login(%s) = %d; body=%s", email, rec.Code, rec.Body.String())
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == auth.SessionCookieName {
				return c
			}
		}
		t.Fatalf("login(%s) returned no session cookie", email)
		return nil
	}

	cookieOwnerA := login(emailOwnerA)
	cookieCashierA := login(emailCashierA)
	cookieWarehouse := login(emailWarehouse)
	cookieOwnerB := login(emailOwnerB)

	doReq := func(method, path string, body any, cookie *http.Cookie, want int) (string, []*http.Cookie) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, jsonRequest(t, method, path, body, cookie))
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d; body=%s", method, path, rec.Code, want, rec.Body.String())
		}
		res := rec.Result()
		defer func() { _ = res.Body.Close() }()
		return rec.Body.String(), res.Cookies()
	}

	// 1. Warehouse role gets 403 on POST /sales.
	clientSale1 := uuid.New()
	payload1 := map[string]any{
		"client_sale_id": clientSale1,
		"session_id":     sessionID,
		"items":          []map[string]any{{"presentation_id": presID, "quantity": "2"}},
		"payments":       []map[string]any{{"method": "nequi", "amount_cents": 400_000}},
	}
	doReq(http.MethodPost, "/sales", payload1, cookieWarehouse, http.StatusForbidden)

	// 2. Cashier creates sale -> 201 Created, MUST NOT see "cogs_cents" in raw JSON!
	rawCreate, _ := doReq(http.MethodPost, "/sales", payload1, cookieCashierA, http.StatusCreated)
	if strings.Contains(rawCreate, "cogs_cents") {
		t.Fatalf("cashier POST /sales response leaked cogs_cents: %s", rawCreate)
	}
	var createdSale SaleDetailBody
	if err := json.Unmarshal([]byte(rawCreate), &createdSale); err != nil {
		t.Fatalf("decode sale: %v", err)
	}
	if createdSale.CreatedBy != cashierAID || createdSale.TotalCents != 400_000 {
		t.Fatalf("unexpected sale: created_by=%s (want %s), total=%d", createdSale.CreatedBy, cashierAID, createdSale.TotalCents)
	}

	// 3. Idempotent replay -> 200 OK, still no cogs_cents for cashier.
	rawReplay, _ := doReq(http.MethodPost, "/sales", payload1, cookieCashierA, http.StatusOK)
	if strings.Contains(rawReplay, "cogs_cents") {
		t.Fatalf("cashier replay leaked cogs_cents: %s", rawReplay)
	}

	// 4. Conflicting payload on same client_sale_id -> 409 Conflict at body.client_sale_id.
	conflictPayload := map[string]any{
		"client_sale_id": clientSale1,
		"session_id":     sessionID,
		"items":          []map[string]any{{"presentation_id": presID, "quantity": "3"}},
		"payments":       []map[string]any{{"method": "nequi", "amount_cents": 600_000}},
	}
	rawConflict, _ := doReq(http.MethodPost, "/sales", conflictPayload, cookieCashierA, http.StatusConflict)
	if !strings.Contains(rawConflict, "body.client_sale_id") {
		t.Fatalf("conflict body = %s, want body.client_sale_id", rawConflict)
	}

	// 5. GET /sales/{id}: cashier sees no cogs_cents, owner DOES see cogs_cents,
	// warehouse gets 403, tenant B gets 404.
	salePath := "/sales/" + createdSale.ID.String()
	rawGetCashier, _ := doReq(http.MethodGet, salePath, nil, cookieCashierA, http.StatusOK)
	if strings.Contains(rawGetCashier, "cogs_cents") {
		t.Fatalf("cashier GET /sales/{id} leaked cogs_cents: %s", rawGetCashier)
	}
	rawGetOwner, _ := doReq(http.MethodGet, salePath, nil, cookieOwnerA, http.StatusOK)
	if !strings.Contains(rawGetOwner, `"cogs_cents":200000`) {
		t.Fatalf("owner GET /sales/{id} missing expected cogs_cents: %s", rawGetOwner)
	}
	doReq(http.MethodGet, salePath, nil, cookieWarehouse, http.StatusForbidden)
	doReq(http.MethodGet, salePath, nil, cookieOwnerB, http.StatusNotFound)

	// 6. PIN switch to Cashier B -> created_by MUST be cashierBID!
	_, pinCookies := doReq(http.MethodPost, "/auth/pin-switch", map[string]any{
		"user_id": cashierBID,
		"pin":     cashierBPIN,
	}, cookieCashierA, http.StatusOK)
	var cookieCashierB *http.Cookie
	for _, c := range pinCookies {
		if c.Name == auth.SessionCookieName {
			cookieCashierB = c
		}
	}
	if cookieCashierB == nil {
		t.Fatalf("pin-switch did not return rotated session cookie")
	}

	// 7. Supervisor PIN approval:
	//    a) Invalid payload (0 items) with wrong PIN -> 422, does NOT increment pin_failed_attempts.
	doReq(http.MethodPost, "/sales", map[string]any{
		"client_sale_id": uuid.New(),
		"session_id":     sessionID,
		"items":          []map[string]any{},
		"payments":       []map[string]any{},
		"approval":       map[string]any{"user_id": adminID, "pin": "999999"},
	}, cookieCashierB, http.StatusUnprocessableEntity)

	getFailedAttempts := func(userID uuid.UUID) int32 {
		t.Helper()
		var n int32
		if err := database.WithTenant(ctx, pool, bizA.TenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT pin_failed_attempts FROM users WHERE tenant_id = $1 AND id = $2`, bizA.TenantID, userID).Scan(&n)
		}); err != nil {
			t.Fatalf("query pin_failed_attempts: %v", err)
		}
		return n
	}
	if got := getFailedAttempts(adminID); got != 0 {
		t.Fatalf("pin_failed_attempts after 422 = %d, want 0", got)
	}

	//    b) Valid payload with wrong supervisor PIN -> 403, increments pin_failed_attempts (persisted!).
	doReq(http.MethodPost, "/sales", map[string]any{
		"client_sale_id": uuid.New(),
		"session_id":     sessionID,
		"items":          []map[string]any{{"presentation_id": presID, "quantity": "1"}},
		"payments":       []map[string]any{{"method": "nequi", "amount_cents": 200_000}},
		"approval":       map[string]any{"user_id": adminID, "pin": "999999"},
	}, cookieCashierB, http.StatusForbidden)
	if got := getFailedAttempts(adminID); got != 1 {
		t.Fatalf("pin_failed_attempts after wrong PIN = %d, want 1", got)
	}

	//    c) Valid payload with right supervisor PIN -> 201, created_by == cashierBID, authorized_by == adminID.
	clientSale2 := uuid.New()
	rawApproved, _ := doReq(http.MethodPost, "/sales", map[string]any{
		"client_sale_id": clientSale2,
		"session_id":     sessionID,
		"items":          []map[string]any{{"presentation_id": presID, "quantity": "1"}},
		"payments":       []map[string]any{{"method": "nequi", "amount_cents": 200_000}},
		"approval":       map[string]any{"user_id": adminID, "pin": supervisorPIN},
	}, cookieCashierB, http.StatusCreated)
	var approvedSale SaleDetailBody
	if err := json.Unmarshal([]byte(rawApproved), &approvedSale); err != nil {
		t.Fatalf("decode approved sale: %v", err)
	}
	if approvedSale.CreatedBy != cashierBID {
		t.Fatalf("created_by after pin-switch = %s, want %s", approvedSale.CreatedBy, cashierBID)
	}
	if approvedSale.AuthorizedBy == nil || *approvedSale.AuthorizedBy != adminID {
		t.Fatalf("authorized_by = %v, want %s", approvedSale.AuthorizedBy, adminID)
	}

	//    d) Replay WITHOUT approval still matches request_hash and returns 200 OK!
	doReq(http.MethodPost, "/sales", map[string]any{
		"client_sale_id": clientSale2,
		"session_id":     sessionID,
		"items":          []map[string]any{{"presentation_id": presID, "quantity": "1"}},
		"payments":       []map[string]any{{"method": "nequi", "amount_cents": 200_000}},
	}, cookieCashierB, http.StatusOK)

	// 8. Line discount > gross points to body.items[0].discount_cents (not body.discount_cents).
	rawDiscErr, _ := doReq(http.MethodPost, "/sales", map[string]any{
		"client_sale_id": uuid.New(),
		"session_id":     sessionID,
		"items":          []map[string]any{{"presentation_id": presID, "quantity": "1", "discount_cents": 200_001}},
		"payments":       []map[string]any{{"method": "nequi", "amount_cents": 200_000}},
	}, cookieCashierB, http.StatusUnprocessableEntity)
	if !strings.Contains(rawDiscErr, "body.items[0].discount_cents") {
		t.Fatalf("line discount 422 did not point at body.items[0].discount_cents: %s", rawDiscErr)
	}

	// 9. GET /sales and GET /sales/{id}: cashiers read only their own sales,
	// totals in the list are for owners and admins, and nothing crosses
	// businesses.
	if createdSale.CashierName != "Cashier A" || createdSale.Seller.DocumentNumber != docA || createdSale.RegisterCode == "" {
		t.Errorf("receipt data = %q, %q, %+v", createdSale.CashierName, createdSale.RegisterCode, createdSale.Seller)
	}
	// The owner sells too, so there is a sale of each of three users.
	rawOwnerSale, _ := doReq(http.MethodPost, "/sales", map[string]any{
		"client_sale_id": uuid.New(),
		"session_id":     sessionID,
		"items":          []map[string]any{{"presentation_id": presID, "quantity": "3"}},
		"payments":       []map[string]any{{"method": "nequi", "amount_cents": 600_000}},
	}, cookieOwnerA, http.StatusCreated)
	var ownerSale SaleDetailBody
	if err := json.Unmarshal([]byte(rawOwnerSale), &ownerSale); err != nil {
		t.Fatalf("decode owner sale: %v", err)
	}
	all := []SaleDetailBody{createdSale, approvedSale, ownerSale}

	// A cashier lists and opens only their own sales. Another user's sale looks
	// like one that does not exist. The pin switch rotated cashier A's session.
	cookieCashierA = login(emailCashierA)
	missing, _ := doReq(http.MethodGet, "/sales/"+uuid.NewString(), nil, cookieCashierA, http.StatusNotFound)
	for _, cashier := range []struct {
		cookie *http.Cookie
		own    SaleDetailBody
	}{{cookieCashierA, createdSale}, {cookieCashierB, approvedSale}} {
		raw, _ := doReq(http.MethodGet, "/sales", nil, cashier.cookie, http.StatusOK)
		var list SaleListOutput
		if err := json.Unmarshal([]byte(raw), &list.Body); err != nil {
			t.Fatalf("decode sales list: %v", err)
		}
		if strings.Contains(raw, "total_cents") || list.Body.Total != 1 || len(list.Body.Items) != 1 || list.Body.Items[0].ID != cashier.own.ID {
			t.Errorf("cashier GET /sales = %s, want only sale %s without its total", raw, cashier.own.ID)
		}
		for _, sale := range all {
			path := "/sales/" + sale.ID.String()
			if sale.ID == cashier.own.ID {
				doReq(http.MethodGet, path, nil, cashier.cookie, http.StatusOK)
				continue
			}
			if got, _ := doReq(http.MethodGet, path, nil, cashier.cookie, http.StatusNotFound); got != missing {
				t.Errorf("another user's sale = %s, want the same as a missing one: %s", got, missing)
			}
			// Filtering by its number does not reveal it either.
			byNumber := fmt.Sprintf("/sales?sale_number=%d", sale.SaleNumber)
			if got, _ := doReq(http.MethodGet, byNumber, nil, cashier.cookie, http.StatusOK); !strings.Contains(got, `"items":[],"total":0`) {
				t.Errorf("cashier GET %s = %s, want no sales", byNumber, got)
			}
		}
	}

	// Owners and admins list every sale with its total and open any of them.
	for role, cookie := range map[string]*http.Cookie{auth.RoleOwner: cookieOwnerA, auth.RoleAdmin: login(emailAdmin)} {
		raw, _ := doReq(http.MethodGet, "/sales", nil, cookie, http.StatusOK)
		var list SaleListOutput
		if err := json.Unmarshal([]byte(raw), &list.Body); err != nil {
			t.Fatalf("decode sales list: %v", err)
		}
		totals := make(map[uuid.UUID]int64, len(list.Body.Items))
		for _, item := range list.Body.Items {
			if item.TotalCents != nil {
				totals[item.ID] = *item.TotalCents
			}
		}
		if list.Body.Total != int64(len(all)) || len(totals) != len(all) {
			t.Errorf("%s GET /sales = %s, want %d sales with totals", role, raw, len(all))
		}
		for _, sale := range all {
			if totals[sale.ID] != sale.TotalCents {
				t.Errorf("%s total of sale %d = %d, want %d", role, sale.SaleNumber, totals[sale.ID], sale.TotalCents)
			}
			doReq(http.MethodGet, "/sales/"+sale.ID.String(), nil, cookie, http.StatusOK)
		}
	}
	doReq(http.MethodGet, "/sales", nil, cookieWarehouse, http.StatusForbidden)
	if raw, _ := doReq(http.MethodGet, "/sales", nil, cookieOwnerB, http.StatusOK); !strings.Contains(raw, `"items":[]`) {
		t.Errorf("another business GET /sales = %s, want no sales", raw)
	}
	if raw, _ := doReq(http.MethodGet, "/sales?date_from=2026-02-31", nil, cookieOwnerA, http.StatusUnprocessableEntity); !strings.Contains(raw, "query.date_from") {
		t.Errorf("GET /sales with an impossible date = %s, want an error at query.date_from", raw)
	}

	// 10. OpenAPI spec documents both 201 and 200 responses with SaleDetailBody for POST /sales.
	rawSpec, _ := doReq(http.MethodGet, "/openapi.json", nil, nil, http.StatusOK)
	var spec struct {
		Paths map[string]struct {
			Post struct {
				Responses map[string]json.RawMessage `json:"responses"`
			} `json:"post"`
		} `json:"paths"`
	}
	if err := json.Unmarshal([]byte(rawSpec), &spec); err != nil {
		t.Fatalf("decode openapi.json: %v", err)
	}
	postSalesResps := spec.Paths["/sales"].Post.Responses
	for _, code := range []string{"200", "201"} {
		if !strings.Contains(string(postSalesResps[code]), "SaleDetailBody") {
			t.Fatalf("POST /sales OpenAPI %s response missing SaleDetailBody: %s", code, string(postSalesResps[code]))
		}
	}
	if !strings.Contains(string(postSalesResps["default"]), "ErrorModel") {
		t.Fatalf("POST /sales OpenAPI default response missing ErrorModel: %s", string(postSalesResps["default"]))
	}
}
