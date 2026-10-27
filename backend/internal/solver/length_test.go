package solver_test

import (
	"errors"
	"slices"
	"testing"

	"lumbercalc/backend/internal/solver"
)

func TestParseLengthRoundTrips(t *testing.T) {
	cases := map[string]string{
		"96":       "96",
		"1.5":      "1.5",
		"0.125":    "0.125",
		"1e-1":     "0.1",
		"0.015625": "0.015625",
		"0":        "0",
		" 11.25\n": "11.25",
		"2.50":     "2.5",
		"0e999999": "0",
	}
	for in, want := range cases {
		l, err := solver.ParseLength(in)
		if err != nil {
			t.Errorf("ParseLength(%q) error %v", in, err)
			continue
		}
		if got := l.String(); got != want {
			t.Errorf("ParseLength(%q).String() = %q, want %q", in, got, want)
		}
	}
}

func TestLengthCmp(t *testing.T) {
	a := mustLength(t, "1.50")
	b := mustLength(t, "1.5")
	c := mustLength(t, "1.75")
	if a.Cmp(b) != 0 {
		t.Fatalf("1.50 Cmp 1.5 = %d, want 0", a.Cmp(b))
	}
	if a.Cmp(c) >= 0 || c.Cmp(a) <= 0 {
		t.Fatalf("1.5 Cmp 1.75 = %d", a.Cmp(c))
	}
}

func mustLength(t *testing.T, token string) solver.Length {
	t.Helper()
	length, err := solver.ParseLength(token)
	if err != nil {
		t.Fatal(err)
	}
	return length
}

const maxLength = "9223372036854.775807"

func TestLengthAdd(t *testing.T) {
	for _, tc := range []struct {
		a, b, want string
		ok         bool
	}{
		{"96", "6", "102", true},
		{"0", "0", "0", true},
		{"0.000001", "1.5", "1.500001", true},
		{maxLength, "0", maxLength, true},
		{maxLength, "0.000001", "0", false},
	} {
		got, ok := mustLength(t, tc.a).Add(mustLength(t, tc.b))
		if ok != tc.ok || (ok && got.String() != tc.want) {
			t.Errorf("%s Add %s = %s, %t, want %s, %t", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}
}

func TestLengthSub(t *testing.T) {
	for _, tc := range []struct {
		a, b, want string
		ok         bool
	}{
		{"174", "6", "168", true},
		{"87", "87", "0", true},
		{"1.5", "0.000001", "1.499999", true},
		{"6", "6.000001", "0", false},
		{"0", "1", "0", false},
	} {
		got, ok := mustLength(t, tc.a).Sub(mustLength(t, tc.b))
		if ok != tc.ok || (ok && got.String() != tc.want) {
			t.Errorf("%s Sub %s = %s, %t, want %s, %t", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}
}

func TestLengthTimes(t *testing.T) {
	for _, tc := range []struct {
		a    string
		n    int64
		want string
		ok   bool
	}{
		{"6", 2, "12", true},
		{"6", 0, "0", true},
		{"0.25", 3, "0.75", true},
		{maxLength, 1, maxLength, true},
		{maxLength, 2, "0", false},
		{"6", -1, "0", false},
	} {
		got, ok := mustLength(t, tc.a).Times(tc.n)
		if ok != tc.ok || (ok && got.String() != tc.want) {
			t.Errorf("%s Times %d = %s, %t, want %s, %t", tc.a, tc.n, got, ok, tc.want, tc.ok)
		}
	}
}

func TestLengthCeilDiv(t *testing.T) {
	for _, tc := range []struct {
		a, step string
		want    int64
	}{
		{"48", "114", 1},
		{"180", "114", 2},
		{"228", "114", 2},
		{"228.000001", "114", 3},
		{"0", "1", 0},
	} {
		if got := mustLength(t, tc.a).CeilDiv(mustLength(t, tc.step)); got != tc.want {
			t.Errorf("%s CeilDiv %s = %d, want %d", tc.a, tc.step, got, tc.want)
		}
	}
}

func TestLengthSplit(t *testing.T) {
	for _, tc := range []struct {
		a    string
		n    int
		want []string
	}{
		{"174", 2, []string{"87", "87"}},
		{"312", 3, []string{"104", "104", "104"}},
		{"101", 2, []string{"50.5", "50.5"}},
		{"112", 3, []string{"37.333334", "37.333333", "37.333333"}},
		{"0.000005", 3, []string{"0.000002", "0.000002", "0.000001"}},
		{"96", 1, []string{"96"}},
	} {
		parts := mustLength(t, tc.a).Split(tc.n)
		got := make([]string, len(parts))
		for i, p := range parts {
			got[i] = p.String()
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s Split %d = %v, want %v", tc.a, tc.n, got, tc.want)
		}
	}
}

func TestParseLengthRejects(t *testing.T) {
	for _, in := range []string{
		"-1", "-0", "", "1/2", "0.0000001", "1 2", "abc", "01",
		"9223372036855", "1e999999999", "1e-999999999",
	} {
		if _, err := solver.ParseLength(in); !errors.Is(err, solver.ErrLength) {
			t.Errorf("ParseLength(%q) error = %v, want ErrLength", in, err)
		}
	}
}
