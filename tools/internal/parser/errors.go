package parser

import (
	"fmt"
	"time"

	"github.com/publicsuffix/list/tools/internal/domain"
)

// ErrInvalidEncoding reports that the input is encoded with
// something other than UTF-8.
type ErrInvalidEncoding struct {
	Encoding string
}

func (e ErrInvalidEncoding) Error() string {
	return fmt.Sprintf("invalid character encoding %s", e.Encoding)
}

// ErrInvalidUnicode reports that a line contains characters that are
// not valid Unicode.
type ErrInvalidUnicode struct {
	SourceRange
}

func (e ErrInvalidUnicode) Error() string {
	return fmt.Sprintf("%s: invalid Unicode character(s)", e.SourceRange.LocationString())
}

// ErrUnexpectedLineBreak reports that a line contains a line break
// character other than \n.
type ErrUnexpectedLineBreak struct {
	SourceRange
}

func (e ErrUnexpectedLineBreak) Error() string {
	return fmt.Sprintf("%s: line break character other than \\n inside line", e.SourceRange.LocationString())
}

// ErrSectionInSuffixBlock reports that a comment within a suffix
// block contains a section delimiter.
type ErrSectionInSuffixBlock struct {
	SourceRange
}

func (e ErrSectionInSuffixBlock) Error() string {
	return fmt.Sprintf("%s: section delimiter not allowed in suffix block comment", e.SourceRange.LocationString())
}

// ErrUnclosedSection reports that a file section was not closed
// properly before EOF.
type ErrUnclosedSection struct {
	Section *Section
}

func (e ErrUnclosedSection) Error() string {
	return fmt.Sprintf("%s: section %q is missing its closing marker", e.Section.SourceRange.LocationString(), e.Section.Name)
}

// ErrNestedSection reports that a file section is being started while
// already within a section.
type ErrNestedSection struct {
	SourceRange
	Name    string
	Section *Section
}

func (e ErrNestedSection) Error() string {
	return fmt.Sprintf("%s: section %q is nested inside section %q (%s)", e.SourceRange.LocationString(), e.Name, e.Section.Name, e.Section.SourceRange.LocationString())
}

// ErrUnstartedSection reports that section end marker was found
// without a corresponding start.
type ErrUnstartedSection struct {
	SourceRange
	Name string
}

func (e ErrUnstartedSection) Error() string {
	return fmt.Sprintf("%s: end marker for non-existent section %q", e.SourceRange.LocationString(), e.Name)
}

// ErrMismatchedSection reports that a file section was started
// under one name but ended under another.
type ErrMismatchedSection struct {
	SourceRange
	EndName string
	Section *Section
}

func (e ErrMismatchedSection) Error() string {
	return fmt.Sprintf("%s: section %q (%s) closed with wrong name %q", e.SourceRange.LocationString(), e.Section.Name, e.Section.SourceRange.LocationString(), e.EndName)
}

// ErrUnknownSectionMarker reports that a line looks like a file section
// marker (e.g. "===BEGIN ICANN DOMAINS==="), but is not one of the
// recognized kinds of marker.
type ErrUnknownSectionMarker struct {
	SourceRange
}

func (e ErrUnknownSectionMarker) Error() string {
	return fmt.Sprintf("%s: unknown kind of section marker", e.SourceRange.LocationString())
}

// MissingEntityName reports that a block of suffixes does not have a
// parseable owner name in its header comment.
type ErrMissingEntityName struct {
	Suffixes *Suffixes
}

func (e ErrMissingEntityName) Error() string {
	return fmt.Sprintf("%s: suffix block has no owner name", e.Suffixes.SourceRange.LocationString())
}

// ErrMissingEntityEmail reports that a block of suffixes does not have a
// parseable contact email address in its header comment.
type ErrMissingEntityEmail struct {
	Suffixes *Suffixes
}

func (e ErrMissingEntityEmail) Error() string {
	return fmt.Sprintf("%s: suffix block has no contact email", e.Suffixes.SourceRange.LocationString())
}

// ErrInvalidSuffix reports that a suffix suffix is not a valid PSL
// entry.
type ErrInvalidSuffix struct {
	SourceRange
	Suffix string
	Err    error
}

func (e ErrInvalidSuffix) Error() string {
	return fmt.Sprintf("%s: invalid suffix %q: %v", e.SourceRange.LocationString(), e.Suffix, e.Err)
}

type ErrCommentPreventsSuffixSort struct {
	SourceRange
}

func (e ErrCommentPreventsSuffixSort) Error() string {
	return fmt.Sprintf("%s: comment prevents full sorting of suffixes", e.SourceRange.LocationString())
}

type ErrCommentPreventsSectionSort struct {
	SourceRange
}

func (e ErrCommentPreventsSectionSort) Error() string {
	return fmt.Sprintf("%s: comment prevents full sorting of PSL section", e.SourceRange.LocationString())
}

type ErrDuplicateSection struct {
	*Section
	FirstDefinition *Section
}

func (e ErrDuplicateSection) Error() string {
	return fmt.Sprintf("%s: duplicate section %q, first definition at %s", e.LocationString(), e.Name, e.FirstDefinition.LocationString())
}

type ErrUnknownSection struct {
	*Section
}

func (e ErrUnknownSection) Error() string {
	return fmt.Sprintf("%s: unknown section %q, allowed sections are 'ICANN DOMAINS' and 'PRIVATE DOMAINS'", e.LocationString(), e.Name)
}

type ErrMissingSection struct {
	Name string
}

func (e ErrMissingSection) Error() string {
	return fmt.Sprintf("missing required section %q", e.Name)
}

// ErrSuffixOutsideSection reports that a block of suffixes is not
// inside any file section.
type ErrSuffixOutsideSection struct {
	Suffixes *Suffixes
}

func (e ErrSuffixOutsideSection) Error() string {
	return fmt.Sprintf("%s: suffix block is outside of any section", e.Suffixes.SourceRange.LocationString())
}

type ErrDuplicateSuffix struct {
	Name            string
	Block                 // Suffix or Wildcard
	FirstDefinition Block // Suffix or Wildcard
}

func (e ErrDuplicateSuffix) Error() string {
	return fmt.Sprintf("%s: duplicate suffix definition for %q, first definition at %s", e.SrcRange().LocationString(), e.Name, e.FirstDefinition.SrcRange().LocationString())
}

type ErrConflictingSuffixAndException struct {
	*Suffix
	Wildcard *Wildcard
}

func (e ErrConflictingSuffixAndException) Error() string {
	return fmt.Sprintf("%s: suffix %s conflicts with exception in wildcard at %s", e.LocationString(), e.Domain, e.Wildcard.LocationString())
}

// ErrIDNADeviation reports that a suffix, wildcard or wildcard
// exception contains an IDNA deviation character, which IDNA2003 and
// IDNA2008 map to different domain names.
type ErrIDNADeviation struct {
	Name  string
	Block // Suffix or Wildcard
}

func (e ErrIDNADeviation) Error() string {
	return fmt.Sprintf("%s: %q contains an IDNA deviation character (ß, ς, ZWNJ or ZWJ), which IDNA2003 and IDNA2008 map to different domain names", e.SrcRange().LocationString(), e.Name)
}

type ErrMissingTXTRecord struct {
	Block
}

func (e ErrMissingTXTRecord) Error() string {
	return fmt.Sprintf("%s: suffix %s has no TXT record", e.SrcRange().LocationString(), suffixDomain(e.Block))
}

type ErrTXTRecordMismatch struct {
	Block
	PR int
}

func (e ErrTXTRecordMismatch) Error() string {
	switch v := e.Block.(type) {
	case *Suffix:
		return fmt.Sprintf("%s: suffix %s has a TXT record pointing to https://github.com/publicsuffix/list/pull/%d, but that PR does not change this suffix", e.SrcRange().LocationString(), v.Domain, e.PR)
	case *Wildcard:
		return fmt.Sprintf("%s: wildcard *.%s has a TXT record pointing to https://github.com/publicsuffix/list/pull/%d, but that PR does not change this wildcard", e.SrcRange().LocationString(), v.Domain, e.PR)
	default:
		panic(fmt.Sprintf("unexpected block type %T in ErrTXTRecordMismatch", e.Block))
	}
}

type ErrTXTCheckFailure struct {
	Block
	Err error
}

func (e ErrTXTCheckFailure) Error() string {
	return fmt.Sprintf("%s: error checking suffix %s: %v", e.SrcRange().LocationString(), suffixDomain(e.Block), e.Err)
}

// ErrMissingSecurityTxt reports that a suffix does not publish a
// security.txt file.
type ErrMissingSecurityTxt struct {
	Block // Suffix or Wildcard
	Err   error
}

func (e ErrMissingSecurityTxt) Error() string {
	dom := suffixDomain(e.Block)
	return fmt.Sprintf("%s: suffix %s has no security.txt at %s: %v", e.SrcRange().LocationString(), dom, securityTxtURL(dom), e.Err)
}

// ErrInvalidSecurityTxt reports that a suffix publishes a security.txt
// file whose content does not meet RFC 9116 requirements.
type ErrInvalidSecurityTxt struct {
	Block // Suffix or Wildcard
	Err   error
}

func (e ErrInvalidSecurityTxt) Error() string {
	dom := suffixDomain(e.Block)
	return fmt.Sprintf("%s: suffix %s has an invalid security.txt at %s: %v", e.SrcRange().LocationString(), dom, securityTxtURL(dom), e.Err)
}

type ErrTXTRecordMultiplePRs struct {
	Block
	PRs []int
}

func (e ErrTXTRecordMultiplePRs) Error() string {
	var name string
	switch v := e.Block.(type) {
	case *Suffix:
		name = v.Domain.String()
	case *Wildcard:
		name = "*." + v.Domain.String()
	default:
		panic(fmt.Sprintf("unexpected block type %T in ErrTXTRecordMultiplePRs", e.Block))
	}
	return fmt.Sprintf("%s: suffix %s has TXT records pointing to PRs %v, but must point to exactly one PR", e.SrcRange().LocationString(), name, e.PRs)
}

// ErrDomainExpiresSoon reports that a registrable domain expires less
// than two years from now.
type ErrDomainExpiresSoon struct {
	Domain domain.Name
	Expiry time.Time
}

func (e ErrDomainExpiresSoon) Error() string {
	return fmt.Sprintf("domain %s expires on %s, but must have at least two years of registration remaining", e.Domain, e.Expiry.Format(time.DateOnly))
}

// ErrDomainExpiryUncheckable reports that the expiration date of a
// registrable domain could not be determined.
type ErrDomainExpiryUncheckable struct {
	Domain domain.Name
	Err    error
}

func (e ErrDomainExpiryUncheckable) Error() string {
	return fmt.Sprintf("could not determine expiration date of domain %s: %v", e.Domain, e.Err)
}
