package auth

import (
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxFullName = 120
	// maxEmail is the limit of the login form.
	maxEmail = 254
)

// browserEmail is the HTML standard's pattern for email inputs, plus a required
// top-level domain. A user with any other email could not submit the login.
var browserEmail = regexp.MustCompile(
	"^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?" +
		"(?:[.][a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$",
)

// NormalizeFullName trims a user's name. Its error is a message for the field.
func NormalizeFullName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	switch {
	case name == "":
		return "", errors.New("must not be blank")
	case utf8.RuneCountInString(name) > maxFullName:
		return "", fmt.Errorf("must have at most %d characters", maxFullName)
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		return "", errors.New("must not contain control characters")
	}
	return name, nil
}

// NormalizeEmail trims an email that its user can log in with. Its error is a
// message for the field.
func NormalizeEmail(raw string) (string, error) {
	email := strings.TrimSpace(raw)
	// The API validates emails with ParseAddress, so both rules must accept it.
	_, err := mail.ParseAddress(email)
	if err != nil || !browserEmail.MatchString(email) || len(email) > maxEmail {
		return "", errors.New("must be a valid email")
	}
	return email, nil
}
