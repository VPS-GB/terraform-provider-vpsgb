package client

import (
	"fmt"
	"strconv"
	"strings"
)

// Money is the API's money object:
//
//	{"amount": "4.99", "currency": "GBP", "period": "month"}   recurring
//	{"amount": "4.99", "currency": "GBP", "period": null}      one-off
//
// Amount is a decimal string with exactly two places and is the TOTAL PAYABLE,
// tax included. It is never a float on the wire and must not become one here:
// compare amounts with AmountPence.
type Money struct {
	Amount   string  `json:"amount"`
	Currency string  `json:"currency"`
	Period   *string `json:"period"`
}

// AmountPence is Amount in integer minor units (pence): "4.99" -> 499.
// It accepts exactly what the API sends (optional minus sign, digits, a point
// and two digits) and errors on anything else rather than guessing.
func (m Money) AmountPence() (int64, error) {
	return AmountPence(m.Amount)
}

// AmountPence parses an API amount string into pence.
func AmountPence(amount string) (int64, error) {
	s := amount
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	whole, frac, ok := strings.Cut(s, ".")
	if !ok || whole == "" || len(frac) != 2 || strings.Trim(whole+frac, "0123456789") != "" {
		return 0, fmt.Errorf("not an API amount: %q", amount)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("not an API amount: %q", amount)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	p := w*100 + f
	if neg {
		p = -p
	}
	return p, nil
}

// Address is one entry of addresses[]. Scope is public or private.
type Address struct {
	Address   string `json:"address"`
	IPVersion int64  `json:"ip_version"`
	Scope     string `json:"scope"`
}

// ListFilter is the collection filter set (?status=, ?group=, ?tag=key:value).
type ListFilter struct {
	Status string
	Group  string
	Tags   map[string]string
}
