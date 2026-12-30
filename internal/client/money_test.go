package client

import (
	"encoding/json"
	"testing"
)

func TestAmountPence(t *testing.T) {
	for in, want := range map[string]int64{"0.00": 0, "4.99": 499, "12.50": 1250, "279.58": 27958, "-0.05": -5, "1000000.00": 100000000} {
		got, err := AmountPence(in)
		if err != nil || got != want {
			t.Errorf("AmountPence(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "4", "4.9", "4.999", ".99", "4,99", "4.99 ", "+4.99", "1e3", "x.00", "4.-1"} {
		if _, err := AmountPence(bad); err == nil {
			t.Errorf("AmountPence(%q) accepted a value the API never sends", bad)
		}
	}
}

func TestMoneyDecodesBothShapes(t *testing.T) {
	var m struct {
		Recurring Money  `json:"recurring"`
		Once      Money  `json:"once"`
		None      *Money `json:"none"`
	}
	raw := `{"recurring":{"amount":"5.00","currency":"GBP","period":"month"},"once":{"amount":"19.99","currency":"GBP","period":null},"none":null}`
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	if m.Recurring.Period == nil || *m.Recurring.Period != "month" || m.Recurring.Amount != "5.00" || m.Recurring.Currency != "GBP" {
		t.Errorf("recurring decoded as %+v", m.Recurring)
	}
	if m.Once.Period != nil || m.None != nil {
		t.Errorf("a one-off period must be nil and a null price a nil pointer: %+v %+v", m.Once, m.None)
	}
	if p, _ := m.Once.AmountPence(); p != 1999 {
		t.Errorf("Money.AmountPence = %d", p)
	}
}
