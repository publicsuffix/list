package parser

import (
	"testing"
)

func TestValidateEntityMetadata(t *testing.T) {
	in := list(
		section(1, 1, "PRIVATE DOMAINS",
			suffixes(1, 1, info("", nil, emails("Example", "example@example.com"), nil, true),
				comment(1, "Submitted by Example <example@example.com>"),
				suffix(2, "example.com"),
			),

			suffixes(2, 2, info("Example Ltd", nil, nil, nil, true),
				comment(1, "Example Ltd"),
				suffix(2, "example.org"),
			),

			suffixes(3, 3, noInfo,
				suffix(1, "example.net"),
			),

			suffixes(4, 4, info("Foo Ltd", nil, emails("Someone", "example@example.com"), nil, true),
				comment(1, "Submitted by Someone <example@example.com>"),
				suffix(2, "blah.example.com"),
			),
		),
	)
	want := []error{
		ErrMissingEntityName{
			Suffixes: suffixes(1, 1,
				info("", nil, emails("Example", "example@example.com"), nil, true),
				comment(1, "Submitted by Example <example@example.com>"),
				suffix(2, "example.com"),
			),
		},
		ErrMissingEntityEmail{
			Suffixes: suffixes(2, 2, info("Example Ltd", nil, nil, nil, true),
				comment(1, "Example Ltd"),
				suffix(2, "example.org"),
			),
		},
		ErrMissingEntityName{
			Suffixes: suffixes(3, 3, noInfo,
				suffix(1, "example.net"),
			),
		},
		ErrMissingEntityEmail{
			Suffixes: suffixes(3, 3, noInfo,
				suffix(1, "example.net"),
			),
		},
	}

	got := validateEntityMetadata(in)
	checkDiff(t, "validateEntityMetadata", got, want)

	// Make the change be a diff and check the reduced error set.
	prev := list(
		section(1, 1, "PRIVATE DOMAINS",
			suffixes(1, 1, info("", nil, emails("Example", "example@example.com"), nil, true),
				comment(1, "Submitted by Example <example@example.com>"),
				suffix(2, "example.com"),
			),

			suffixes(2, 2, info("Example Ltd", nil, nil, nil, true),
				comment(1, "Example Ltd"),
				suffix(2, "example.org"),
			),

			suffixes(3, 3, info("Foo Ltd", nil, emails("Someone", "example@example.com"), nil, true),
				comment(1, "Submitted by Someone <example@example.com>"),
				suffix(2, "blah.example.com"),
			),
		),
	)

	in.SetBaseVersion(prev, false)
	got = validateEntityMetadata(in)

	// Second suffix block no longer reports any errors. First one
	// still does, because its empty name is a dupe of the last block.
	want = []error{
		ErrMissingEntityName{
			Suffixes: suffixes(1, 1,
				info("", nil, emails("Example", "example@example.com"), nil, true),
				markUnchanged(comment(1, "Submitted by Example <example@example.com>")),
				markUnchanged(suffix(2, "example.com")),
			),
		},
		ErrMissingEntityName{
			Suffixes: suffixes(3, 3, noInfo,
				suffix(1, "example.net"),
			),
		},
		ErrMissingEntityEmail{
			Suffixes: suffixes(3, 3, noInfo,
				suffix(1, "example.net"),
			),
		},
	}

	checkDiff(t, "validateEntityMetadata (changed blocks only)", got, want)
}

func TestValidateExpectedSections(t *testing.T) {
	tests := []struct {
		name string
		in   *List
		want []error
	}{
		{
			name: "ok",
			in: list(
				section(1, 1, "ICANN DOMAINS"),
				section(2, 2, "PRIVATE DOMAINS"),
			),
			want: nil,
		},
		{
			name: "all_missing",
			in:   list(),
			want: []error{
				ErrMissingSection{"ICANN DOMAINS"},
				ErrMissingSection{"PRIVATE DOMAINS"},
			},
		},
		{
			name: "one_missing",
			in: list(
				section(1, 1, "ICANN DOMAINS"),
			),
			want: []error{
				ErrMissingSection{"PRIVATE DOMAINS"},
			},
		},
		{
			name: "unknown",
			in: list(
				section(1, 1, "ICANN DOMAINS"),
				section(2, 2, "PRIVATE DOMAINS"),
				section(3, 3, "NON EUCLIDEAN DOMAINS"),
			),
			want: []error{
				ErrUnknownSection{section(3, 3, "NON EUCLIDEAN DOMAINS")},
			},
		},
		{
			name: "duplicate_known",
			in: list(
				section(1, 1, "ICANN DOMAINS"),
				section(2, 2, "PRIVATE DOMAINS"),
				section(3, 3, "ICANN DOMAINS"),
			),
			want: []error{
				ErrDuplicateSection{
					section(3, 3, "ICANN DOMAINS"),
					section(1, 1, "ICANN DOMAINS"),
				},
			},
		},
		{
			name: "duplicate_unknown",
			in: list(
				section(1, 1, "RIDICULOUS DOMAINS"),
				section(2, 2, "ICANN DOMAINS"),
				section(3, 3, "PRIVATE DOMAINS"),
				section(4, 4, "RIDICULOUS DOMAINS"),
			),
			want: []error{
				ErrUnknownSection{section(1, 1, "RIDICULOUS DOMAINS")},
				ErrUnknownSection{section(4, 4, "RIDICULOUS DOMAINS")},
			},
		},
		{
			name: "suffix_outside_section",
			in: list(
				section(1, 1, "ICANN DOMAINS"),
				section(2, 2, "PRIVATE DOMAINS"),
				suffixes(3, 5, info("Example", nil, emails("Example", "example@example.com"), nil, true),
					comment(3, "Example", "Submitted by Example <example@example.com>"),
					suffix(5, "example.com"),
				),
			),
			want: []error{
				ErrSuffixOutsideSection{
					suffixes(3, 5, info("Example", nil, emails("Example", "example@example.com"), nil, true),
						comment(3, "Example", "Submitted by Example <example@example.com>"),
						suffix(5, "example.com"),
					),
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := validateExpectedSections(tc.in)
			checkDiff(t, "validateExpectedSections output", got, tc.want)
		})
	}
}

func TestValidateSuffixUniqueness(t *testing.T) {
	tests := []struct {
		name string
		in   *List
		want []error
	}{
		{
			name: "ok",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						suffix(3, "foo.com"),
						suffix(4, "bar.com"),
					),
				),
			),
			want: nil,
		},

		{
			name: "dupe_suffixes",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						suffix(3, "foo.com"),
						suffix(4, "bar.com"),
						suffix(5, "foo.com"),
					),
				),
			),
			want: []error{
				ErrDuplicateSuffix{"foo.com", suffix(5, "foo.com"), suffix(3, "foo.com")},
			},
		},

		{
			name: "dupe_wildcards",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						wildcard(3, 4, "foo.com"),
						suffix(4, "bar.com"),
						wildcard(5, 6, "foo.com"),
					),
				),
			),
			want: []error{
				ErrDuplicateSuffix{"*.foo.com", wildcard(5, 6, "foo.com"), wildcard(3, 4, "foo.com")},
			},
		},

		{
			name: "dupe_wildcard_exceptions",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						wildcard(3, 4, "foo.com", "a", "b", "c", "a"),
						suffix(4, "bar.com"),
						suffix(5, "b.foo.com"),
					),
				),
			),
			want: []error{
				ErrConflictingSuffixAndException{
					Suffix:   suffix(5, "b.foo.com"),
					Wildcard: wildcard(3, 4, "foo.com", "a", "b", "c", "a"),
				},
			},
		},

		{
			name: "dupe_spanning_blocks_and_sections",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						suffix(3, "foo.com"),
						suffix(4, "bar.com"),
					),
					suffixes(5, 6, noInfo,
						suffix(6, "foo.com"),
					),
				),
				section(7, 8, "ICANN DOMAINS",
					suffixes(8, 9, noInfo,
						suffix(9, "qux.com"),
						suffix(10, "foo.com"),
					),
				),
			),
			want: []error{
				ErrDuplicateSuffix{"foo.com", suffix(6, "foo.com"), suffix(3, "foo.com")},
				ErrDuplicateSuffix{"foo.com", suffix(10, "foo.com"), suffix(3, "foo.com")},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := validateSuffixUniqueness(tc.in)
			checkDiff(t, "validateSuffixUniqueness", got, tc.want)
		})
	}
}

func TestValidateIDNADeviations(t *testing.T) {
	tests := []struct {
		name string
		in   *List
		want []error
	}{
		{
			name: "ok",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						suffix(3, "fass.de"),
						suffix(4, "παράδειγμα.gr"),
						wildcard(5, 6, "example.com", "www"),
					),
				),
			),
			want: nil,
		},

		{
			name: "sharp_s",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						suffix(3, "faß.de"),
					),
				),
			),
			want: []error{
				ErrIDNADeviation{"faß.de", suffix(3, "faß.de")},
			},
		},

		{
			name: "final_sigma_wildcard",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						wildcard(3, 4, "ας.gr"),
					),
				),
			),
			want: []error{
				ErrIDNADeviation{"*.ας.gr", wildcard(3, 4, "ας.gr")},
			},
		},

		{
			name: "zwj_suffix",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						suffix(3, "\u0915\u094d\u200d\u0937.in"),
					),
				),
			),
			want: []error{
				ErrIDNADeviation{"\u0915\u094d\u200d\u0937.in", suffix(3, "\u0915\u094d\u200d\u0937.in")},
			},
		},

		{
			name: "zwnj_exception",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						wildcard(3, 5, "example.in", "www", "\u0915\u094d\u200c\u0937"),
					),
				),
			),
			want: []error{
				ErrIDNADeviation{"!\u0915\u094d\u200c\u0937.example.in", wildcard(3, 5, "example.in", "www", "\u0915\u094d\u200c\u0937")},
			},
		},

		{
			name: "unchanged",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						markUnchanged(suffix(3, "faß.de")),
					),
				),
			),
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := validateIDNADeviations(tc.in)
			checkDiff(t, "validateIDNADeviations", got, tc.want)
		})
	}
}

func TestValidateIDNA2003Mapping(t *testing.T) {
	tests := []struct {
		name string
		in   *List
		want []error
	}{
		{
			name: "ok",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						suffix(3, "faß.de"),
						suffix(4, "παράδειγμα.gr"),
						wildcard(5, 6, "example.com", "www"),
					),
				),
			),
			want: nil,
		},

		{
			name: "uppercase_cherokee_suffix",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						suffix(3, "\u13a0a.example"),
					),
				),
			),
			want: []error{
				ErrIDNA2003Mismatch{"\u13a0a.example", "\uab70a.example", suffix(3, "\u13a0a.example")},
			},
		},

		{
			name: "todo_soft_hyphen_wildcard",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						wildcard(3, 4, "ab\u1806.example"),
					),
				),
			),
			want: []error{
				ErrIDNA2003Mismatch{"*.ab\u1806.example", "*.ab.example", wildcard(3, 4, "ab\u1806.example")},
			},
		},

		{
			name: "uppercase_cherokee_exception",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						wildcard(3, 5, "example.com", "\u13a0a", "www"),
					),
				),
			),
			want: []error{
				ErrIDNA2003Mismatch{"!\u13a0a.example.com", "!\uab70a.example.com", wildcard(3, 5, "example.com", "\u13a0a", "www")},
			},
		},

		{
			name: "unchanged",
			in: list(
				section(1, 2, "PRIVATE DOMAINS",
					suffixes(2, 3, noInfo,
						markUnchanged(suffix(3, "\u13a0a.example")),
					),
				),
			),
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := validateIDNA2003Mapping(tc.in)
			checkDiff(t, "validateIDNA2003Mapping", got, tc.want)
		})
	}
}

func TestValidateOffline(t *testing.T) {
	in := list(
		section(1, 3, "ICANN DOMAINS",
			suffixes(2, 3, noInfo,
				wildcard(2, 3, "foo.com", "www"),
			),
		),
		section(4, 9, "PRIVATE DOMAINS",
			suffixes(5, 9, info("Example", nil, emails("Example", "example@example.com"), nil, true),
				comment(5, "Example", "Submitted by Example <example@example.com>"),
				suffix(7, "bar.com"),
				suffix(8, "bar.com"),
				suffix(9, "www.foo.com"),
				suffix(10, "faß.de"),
				suffix(11, "\u13a0a.example"),
			),
		),
		section(10, 11, "NON EUCLIDEAN DOMAINS"),
	)
	want := []error{
		ErrUnknownSection{section(10, 11, "NON EUCLIDEAN DOMAINS")},
		ErrDuplicateSuffix{"bar.com", suffix(8, "bar.com"), suffix(7, "bar.com")},
		ErrConflictingSuffixAndException{
			Suffix:   suffix(9, "www.foo.com"),
			Wildcard: wildcard(2, 3, "foo.com", "www"),
		},
		ErrIDNADeviation{"faß.de", suffix(10, "faß.de")},
		ErrIDNA2003Mismatch{"\u13a0a.example", "\uab70a.example", suffix(11, "\u13a0a.example")},
	}

	got := ValidateOffline(in)
	checkDiff(t, "ValidateOffline", got, want)
}
