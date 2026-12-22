package auth

import "slices"

// Fixed application roles matching the users.role CHECK constraint.
const (
	RoleOwner     = "owner"
	RoleAdmin     = "admin"
	RoleCashier   = "cashier"
	RoleWarehouse = "warehouse"
)

// IsValidRole reports whether role is one of Kipu's four fixed roles.
func IsValidRole(role string) bool {
	switch role {
	case RoleOwner, RoleAdmin, RoleCashier, RoleWarehouse:
		return true
	default:
		return false
	}
}

// HasRole reports whether role is present in allowed.
func HasRole(role string, allowed ...string) bool {
	return slices.Contains(allowed, role)
}
