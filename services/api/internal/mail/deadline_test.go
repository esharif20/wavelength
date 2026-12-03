package mail

import (
	"testing"
	"time"
)

func TestDeadlineResolvesAgainstTheEmailDate(t *testing.T) {
	// Thursday 3 December 2026, 10:00 London (GMT).
	sent := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	at := func(y int, m time.Month, d, h, mi int) time.Time {
		return time.Date(y, m, d, h, mi, 0, 0, london).UTC()
	}
	cases := []struct {
		text string
		want time.Time
		ok   bool
	}{
		{"Hello. Please complete the assessment within 7 days. Good luck.", at(2026, 12, 10, 23, 59), true},
		{"You have 72 hours. Submit within 72 hours of this email.", sent.Add(72 * time.Hour), true},
		{"Please finish within 5 working days.", at(2026, 12, 10, 23, 59), true},
		{"The test must be completed by 12 December.", at(2026, 12, 12, 23, 59), true},
		{"Deadline: Friday 11th Dec 2026 at 5pm.", at(2026, 12, 11, 17, 0), true},
		{"Please respond by January 5.", at(2027, 1, 5, 23, 59), true},
		{"Complete before 2026-12-20 23:00.", at(2026, 12, 20, 23, 0), true},
		{"The link expires on 15/12/2026.", at(2026, 12, 15, 23, 59), true},
		{"You applied on 1 December. We will be in touch.", time.Time{}, false},
		{"Please complete the assessment soon.", time.Time{}, false},
		{"Due by 31 June.", time.Time{}, false},
	}
	for _, c := range cases {
		got, s, ok := Deadline(c.text, sent)
		if ok != c.ok || !got.Equal(c.want) {
			t.Errorf("%q: got %v %v, want %v", c.text, got, ok, c.want)
		}
		if ok && s == "" {
			t.Errorf("%q: no sentence", c.text)
		}
	}
}
