// Package config loads the API runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

const defaultHTTPAddr = ":8080"

var (
	// ErrMissingDatabaseURL is returned when DATABASE_URL is not set.
	ErrMissingDatabaseURL = errors.New("config: DATABASE_URL is required")
	// ErrInvalidCookieSecure is returned when COOKIE_SECURE is not a valid boolean.
	ErrInvalidCookieSecure = errors.New("config: COOKIE_SECURE must be a boolean")
	// ErrInvalidPrivacyPolicyRequired is returned when PRIVACY_POLICY_REQUIRED is
	// not a valid boolean.
	ErrInvalidPrivacyPolicyRequired = errors.New("config: PRIVACY_POLICY_REQUIRED must be a boolean")
	// ErrInvalidTrustedProxies is returned when TRUSTED_PROXY_CIDRS has an entry
	// that is neither a CIDR nor an IP address, or that writes IPv4 as IPv6.
	ErrInvalidTrustedProxies = errors.New("config: TRUSTED_PROXY_CIDRS must be comma-separated CIDRs or IP addresses, with IPv4 written as IPv4")
)

// Config holds the settings the API server needs to start.
type Config struct {
	// HTTPAddr is the TCP address the HTTP server listens on (HTTP_ADDR).
	HTTPAddr string
	// DatabaseURL is the PostgreSQL connection string for the application role (DATABASE_URL).
	DatabaseURL string
	// CookieSecure sets the Secure attribute on session cookies (COOKIE_SECURE, default true).
	CookieSecure bool
	// TrustedProxies are the reverse proxies whose X-Forwarded-For header is
	// believed (TRUSTED_PROXY_CIDRS, default none).
	TrustedProxies []netip.Prefix
	// PrivacyPolicyRequired holds back users who have not accepted the privacy
	// policy (PRIVACY_POLICY_REQUIRED, default false).
	PrivacyPolicyRequired bool
}

// Load builds a Config from the variables returned by getenv, applying defaults
// for optional values. Pass os.Getenv in production code.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:     getenv("HTTP_ADDR"),
		DatabaseURL:  getenv("DATABASE_URL"),
		CookieSecure: true,
	}

	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = defaultHTTPAddr
	}

	if cfg.DatabaseURL == "" {
		return Config{}, ErrMissingDatabaseURL
	}

	if raw := getenv("COOKIE_SECURE"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, ErrInvalidCookieSecure
		}
		cfg.CookieSecure = v
	}

	if raw := getenv("PRIVACY_POLICY_REQUIRED"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, ErrInvalidPrivacyPolicyRequired
		}
		cfg.PrivacyPolicyRequired = v
	}

	proxies, err := parsePrefixes(getenv("TRUSTED_PROXY_CIDRS"))
	if err != nil {
		return Config{}, err
	}
	cfg.TrustedProxies = proxies

	return cfg, nil
}

// parsePrefixes reads a comma-separated list of CIDRs and single IP addresses.
func parsePrefixes(raw string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			addr, addrErr := netip.ParseAddr(entry)
			if addrErr != nil || addr.Zone() != "" {
				return nil, fmt.Errorf("%w: %q", ErrInvalidTrustedProxies, entry)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		// Peers are unmapped to IPv4 before the lookup, so this would never match.
		if prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("%w: %q", ErrInvalidTrustedProxies, entry)
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}
