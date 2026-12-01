package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckDealSlug(t *testing.T) {
	for _, s := range []string{"", "acme", "acme-series-a", "a1-2b"} {
		if err := checkDealSlug(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for s, hint := range map[string]string{
		"Acme": "lowercase", "acme_sale": "lowercase", "-acme": "lowercase", "acme-": "lowercase",
		"acme--sale": "lowercase", " acme": "lowercase", "dl_acme": "--slug acme", "dl_": "lowercase",
	} {
		var e *Error
		if err := checkDealSlug(s); !errors.As(err, &e) || e.Code != CodeInvalidValue || e.Details["field"] != "slug" || !strings.Contains(e.Hint, hint) {
			t.Errorf("%q: %v", s, err)
		}
	}
}
