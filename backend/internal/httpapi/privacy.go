package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
)

type privacyPolicyOutput struct {
	Body struct {
		Version       string   `json:"version" doc:"Version to accept."`
		EffectiveDate string   `json:"effective_date" format:"date" doc:"First day it applies."`
		Title         string   `json:"title" doc:"Title in Spanish."`
		SummaryPoints []string `json:"summary_points" nullable:"false" doc:"Main points in Spanish."`
		Body          string   `json:"body" doc:"Full text in Spanish, as Markdown."`
		Required      bool     `json:"required" doc:"Whether users must accept it to use the application."`
	}
}

type policyAcceptanceInput struct {
	Body struct {
		Version string `json:"version" minLength:"1" maxLength:"32" doc:"Version of the policy the user read."`
	}
}

func registerPrivacy(api huma.API, db database.Beginner, sessions *scs.SessionManager, policy policyCheck) {
	huma.Register(api, huma.Operation{
		OperationID: "get-privacy-policy",
		Method:      http.MethodGet,
		Path:        "/privacy-policy",
		Summary:     "Get the privacy policy for users",
		Description: "Public, so it can be read before signing in.",
		Tags:        []string{"Privacy"},
	}, func(_ context.Context, _ *struct{}) (*privacyPolicyOutput, error) {
		p := auth.CurrentUserPolicy()
		out := &privacyPolicyOutput{}
		out.Body.Version = p.Version
		out.Body.EffectiveDate = p.EffectiveDate
		out.Body.Title = p.Title
		out.Body.SummaryPoints = p.SummaryPoints
		out.Body.Body = p.Body
		out.Body.Required = policy.required
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "accept-privacy-policy",
		Method:      http.MethodPost,
		Path:        "/auth/me/policy-acceptance",
		Summary:     "Accept the privacy policy",
		Tags:        []string{"Privacy"},
		Security:    sessionSecurity(),
		Metadata:    allowWhilePolicyDue(),
		Errors:      []int{http.StatusConflict},
	}, func(ctx context.Context, input *policyAcceptanceInput) (*PrincipalOutput, error) {
		principal, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if err := auth.AcceptPolicy(ctx, db, principal, input.Body.Version); err != nil {
			if errors.Is(err, auth.ErrOutdatedPolicy) {
				const msg = "the privacy policy changed; read the current one"
				return nil, huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.version", Message: msg})
			}
			return nil, huma.Error500InternalServerError("internal server error")
		}
		auth.ClearPolicyDue(ctx, sessions)
		principal.PolicyAcceptanceRequired = false
		return principalOutput(principal), nil
	})
}
