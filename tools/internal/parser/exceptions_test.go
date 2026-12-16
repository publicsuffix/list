package parser

import (
	"maps"
	"os"
	"slices"
	"testing"
)

func TestExemptFromTXT(t *testing.T) {
	tests := []struct {
		name string
		in   Block
		want bool
	}{
		{"legacy suffix", suffix(1, "appspot.com"), true},
		{"wildcard with the base of a legacy suffix", wildcard(1, 2, "appspot.com"), false},
		{"legacy wildcard", wildcard(1, 2, "stg.dev"), true},
		{"legacy wildcard with a new exception", wildcard(1, 3, "stg.dev", "foo"), false},
		{"suffix with the base of a legacy wildcard", suffix(1, "stg.dev"), false},
		{"suffix removed from the PSL", suffix(1, "blogspot.de"), false},
		{"unlisted suffix", suffix(1, "example.com"), false},
	}

	for _, tc := range tests {
		if got := exemptFromTXT(tc.in); got != tc.want {
			t.Errorf("%s: exemptFromTXT = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestMissingTXTRulesExist verifies that every rule exempt from TXT
// verification is still in the private domains section. A rule that
// was removed from the PSL must lose its exemption, otherwise it can
// be added back without proof of control over the domain.
func TestMissingTXTRulesExist(t *testing.T) {
	bs, err := os.ReadFile("../../../public_suffix_list.dat")
	if err != nil {
		t.Fatal(err)
	}
	psl, errs := Parse(bs)
	if len(errs) > 0 {
		t.Fatalf("Parse errors: %v", errs)
	}

	rules := map[string]bool{}
	for _, section := range BlocksOfType[*Section](psl) {
		if section.Name != "PRIVATE DOMAINS" {
			continue
		}
		for _, suf := range BlocksOfType[*Suffix](section) {
			rules[suf.Domain.String()] = true
		}
		for _, wild := range BlocksOfType[*Wildcard](section) {
			base := wild.Domain.String()
			rules["*."+base] = true
			for _, exc := range wild.Exceptions {
				rules["!"+exc.String()+"."+base] = true
			}
		}
	}

	for _, rule := range slices.Sorted(maps.Keys(missingTXT)) {
		if !rules[rule] {
			t.Errorf("missingTXT exempts %q, which is not in the private domains section; remove it from exceptions.go", rule)
		}
	}
}
