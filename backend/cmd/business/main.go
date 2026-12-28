// Command business lets the Kipu team open a business and choose its modules
// without touching SQL. It connects as the application role, like the API.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/config"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
)

const usage = `Usage:
  business create -app-url URL -legal-name NAME -document NUMBER [-document-type nit] [-dv DIGIT]
                  -tax-regime responsable_iva|no_responsable -owner-name NAME -owner-email EMAIL
  business renew-access -app-url URL -owner-email EMAIL
  business modules enable|disable -tenant ID -module lots

create opens a business and prints a one-time link for its owner to choose a
password. renew-access prints a new link when the first one expired unused.
modules turns an optional module on or off: lots tracks stock by lot and expiry
date. Products already tracked by lot stay that way after disabling it.
DATABASE_URL must connect as the application role.
`

var errUsage = errors.New("expected create, renew-access, or modules; run business help")

func main() {
	err := run(context.Background(), os.Args[1:], os.Stdout)
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(os.Stderr, usage)
	case err != nil:
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}

	flags := newFlags(args[0])
	appURL := flags.String("app-url", "", "")
	email := flags.String("owner-email", "", "")

	switch args[0] {
	case "create":
		var in signup.Input
		flags.StringVar(&in.Fiscal.LegalName, "legal-name", "", "")
		flags.StringVar(&in.Fiscal.DocumentType, "document-type", "nit", "")
		flags.StringVar(&in.Fiscal.DocumentNumber, "document", "", "")
		flags.StringVar(&in.Fiscal.TaxRegime, "tax-regime", "", "")
		flags.StringVar(&in.OwnerName, "owner-name", "", "")
		flags.Func("dv", "", func(raw string) error {
			digit, err := strconv.ParseInt(raw, 10, 16)
			if err != nil {
				return errors.New("must be a digit")
			}
			dv := int16(digit)
			in.Fiscal.VerificationDigit = &dv
			return nil
		})
		base, err := parse(flags, args[1:], appURL)
		if err != nil {
			return err
		}
		in.OwnerEmail = *email

		return withPool(ctx, func(pool *pgxpool.Pool) error {
			business, err := signup.CreateBusiness(ctx, pool, in)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(out, "Business created:", business.TenantID); err != nil {
				return err
			}
			return printAccess(out, base, in.OwnerEmail, business.Setup)
		})

	case "renew-access":
		base, err := parse(flags, args[1:], appURL)
		if err != nil {
			return err
		}
		return withPool(ctx, func(pool *pgxpool.Pool) error {
			setup, err := auth.RenewPasswordSetup(ctx, pool, *email)
			if err != nil {
				return err
			}
			return printAccess(out, base, *email, setup)
		})

	case "modules":
		if len(args) < 2 || (args[1] != "enable" && args[1] != "disable") {
			return errors.New("expected modules enable or modules disable")
		}
		flags := newFlags("modules")
		tenant := flags.String("tenant", "", "")
		module := flags.String("module", "", "")
		if err := parseFlags(flags, args[2:]); err != nil {
			return err
		}
		tenantID, err := uuid.Parse(*tenant)
		if err != nil || tenantID == uuid.Nil {
			return errors.New("-tenant must be the ID of a business")
		}
		if *module == "" {
			return errors.New("-module is required")
		}
		return withPool(ctx, func(pool *pgxpool.Pool) error {
			enabled, err := signup.SetModule(ctx, pool, tenantID, *module, args[1] == "enable")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "Enabled modules of %s: %s\n", tenantID, cmp.Or(strings.Join(enabled, ", "), "none"))
			return err
		})

	case "help", "-h", "-help", "--help":
		return flag.ErrHelp

	default:
		return errUsage
	}
}

func newFlags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

func parseFlags(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q; quote values that have spaces", flags.Arg(0))
	}
	return nil
}

// parse reads the flags and returns the address of the app. It fails before
// anything is created, since the access is printed only once.
func parse(flags *flag.FlagSet, args []string, appURL *string) (*url.URL, error) {
	if err := parseFlags(flags, args); err != nil {
		return nil, err
	}
	base, err := url.Parse(*appURL)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return nil, errors.New("-app-url must be the address of the app, such as https://app.example.com")
	}
	return base, nil
}

func withPool(ctx context.Context, fn func(pool *pgxpool.Pool) error) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := database.RequireRLSRole(ctx, pool); err != nil {
		return err
	}
	return fn(pool)
}

// printAccess writes the link with the token in the fragment, which browsers
// never send to a server, so it stays out of access logs. The owner has to type
// the same email, so showing it exposes a typo in time.
func printAccess(out io.Writer, base *url.URL, email string, setup auth.PasswordSetup) error {
	link := base.JoinPath("crear-clave")
	link.Fragment = setup.Token
	_, err := fmt.Fprintf(out, "One-time link for %s, valid until %s:\n%s\n",
		email, setup.ExpiresAt.Local().Format("2006-01-02 15:04 -07:00"), link)
	return err
}
