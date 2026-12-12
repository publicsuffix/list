package parser

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/creachadair/mds/mapset"
	"github.com/creachadair/taskgroup"
	"github.com/publicsuffix/list/tools/internal/domain"
	"github.com/publicsuffix/list/tools/internal/githistory"
	"github.com/publicsuffix/list/tools/internal/github"
	"golang.org/x/text/unicode/norm"
)

// ValidateOffline runs offline validations on a parsed PSL.
func ValidateOffline(l *List) []error {
	var ret []error

	for _, block := range BlocksOfType[*Section](l) {
		if block.Name == "PRIVATE DOMAINS" {
			ret = append(ret, validateEntityMetadata(block)...)
			break
		}
	}
	ret = append(ret, validateExpectedSections(l)...)
	ret = append(ret, validateSuffixUniqueness(l)...)
	ret = append(ret, validateIDNADeviations(l)...)
	ret = append(ret, validateIDNA2003Mapping(l)...)

	return ret
}

// validateEntityMetadata verifies that all suffix blocks have some
// kind of entity name.
func validateEntityMetadata(block Block) []error {
	var ret []error
	for _, block := range BlocksOfType[*Suffixes](block) {
		if !block.Changed() {
			continue
		}

		if block.Info.Name == "" {
			ret = append(ret, ErrMissingEntityName{
				Suffixes: block,
			})
		}
		if len(block.Info.Maintainers) == 0 && !exemptFromContactInfo(block.Info.Name) {
			ret = append(ret, ErrMissingEntityEmail{
				Suffixes: block,
			})
		}
	}
	return ret
}

// validateExpectedSections verifies that the two top-level sections
// (ICANN and private domains) exist, are not duplicated, that no
// other sections are present, and that no suffixes are outside of a
// section.
func validateExpectedSections(block Block) (errs []error) {
	// Use an ordered set for the wanted sections, so that we can
	// check section names in O(1) but also report missing sections in
	// a deterministic order.
	wanted := mapset.New("ICANN DOMAINS", "PRIVATE DOMAINS")
	found := map[string]*Section{}
	for _, section := range BlocksOfType[*Section](block) {
		if !wanted.Has(section.Name) && section.Changed() {
			errs = append(errs, ErrUnknownSection{section})
		} else if other, ok := found[section.Name]; ok && (section.Changed() || other.Changed()) {
			errs = append(errs, ErrDuplicateSection{section, other})
		} else {
			found[section.Name] = section
		}
	}

	for _, name := range slices.Sorted(maps.Keys(wanted)) {
		if _, ok := found[name]; !ok {
			errs = append(errs, ErrMissingSection{name})
		}
	}

	// Suffixes outside of a section get none of the per-section
	// checks, such as entity metadata and _psl TXT validation for
	// private domains.
	for _, child := range block.Children() {
		if suffixes, ok := child.(*Suffixes); ok && suffixes.Changed() {
			errs = append(errs, ErrSuffixOutsideSection{suffixes})
		}
	}

	return errs
}

// validateSuffixUniqueness verifies that suffixes only appear once
// each.
func validateSuffixUniqueness(block Block) (errs []error) {
	suffixes := map[string]*Suffix{}    // domain.Name.String() -> Suffix
	wildcards := map[string]*Wildcard{} // base domain.Name.String() -> Wildcard

	for _, suffix := range BlocksOfType[*Suffix](block) {
		name := suffix.Domain.String()
		if other, ok := suffixes[name]; ok && (suffix.Changed() || other.Changed()) {
			errs = append(errs, ErrDuplicateSuffix{name, suffix, other})
		} else {
			suffixes[name] = suffix
		}
	}

	for _, wildcard := range BlocksOfType[*Wildcard](block) {
		name := wildcard.Domain.String()
		if other, ok := wildcards[name]; ok && (wildcard.Changed() || other.Changed()) {
			errs = append(errs, ErrDuplicateSuffix{"*." + name, wildcard, other})
		} else {
			wildcards[name] = wildcard
		}

		for _, exc := range wildcard.Exceptions {
			fqdn, err := wildcard.Domain.AddPrefix(exc)
			if err != nil && wildcard.Changed() {
				errs = append(errs, err)
				continue
			}
			name := fqdn.String()
			if suffix, ok := suffixes[name]; ok && (wildcard.Changed() || suffix.Changed()) {
				errs = append(errs, ErrConflictingSuffixAndException{suffix, wildcard})
			}
		}
	}

	return errs
}

// idnaDeviations are the IDNA deviation characters: U+00DF (ß),
// U+03C2 (ς), U+200C (ZWNJ) and U+200D (ZWJ). IDNA2008, and the
// non-transitional processing that package domain uses, keep them,
// but IDNA2003 maps them to "ss", U+03C3 (σ) and nothing
// respectively.
const idnaDeviations = "\u00df\u03c2\u200c\u200d"

// validateIDNADeviations verifies that suffixes, wildcards and
// wildcard exceptions do not contain IDNA deviation characters.
//
// A rule containing one names a different domain depending on the
// IDNA version that a PSL consumer uses. For example, Firefox's
// prepare_tlds.py and libpsl's psl-make-dafsa convert rules with
// Python's IDNA2003 codec and turn "faß.de" into "fass.de", while
// the _psl TXT check and IDNA2008 consumers use "xn--fa-hia.de".
func validateIDNADeviations(block Block) (errs []error) {
	for _, suffix := range BlocksOfType[*Suffix](block) {
		if name := suffix.Domain.String(); suffix.Changed() && strings.ContainsAny(name, idnaDeviations) {
			errs = append(errs, ErrIDNADeviation{name, suffix})
		}
	}

	for _, wildcard := range BlocksOfType[*Wildcard](block) {
		if !wildcard.Changed() {
			continue
		}
		base := wildcard.Domain.String()
		if strings.ContainsAny(base, idnaDeviations) {
			errs = append(errs, ErrIDNADeviation{"*." + base, wildcard})
		}
		for _, exc := range wildcard.Exceptions {
			if strings.ContainsAny(exc.String(), idnaDeviations) {
				errs = append(errs, ErrIDNADeviation{"!" + exc.String() + "." + base, wildcard})
			}
		}
	}

	return errs
}

// idna2003Deleted are the characters of RFC 3454 table B.1, which
// IDNA2003 deletes from a label.
var idna2003Deleted = []rune{
	0x00ad, 0x034f, 0x1806, 0x180b, 0x180c, 0x180d,
	0x200b, 0x200c, 0x200d, 0x2060,
	0xfe00, 0xfe01, 0xfe02, 0xfe03, 0xfe04, 0xfe05, 0xfe06, 0xfe07,
	0xfe08, 0xfe09, 0xfe0a, 0xfe0b, 0xfe0c, 0xfe0d, 0xfe0e, 0xfe0f,
	0xfeff,
}

// idna2003Name returns name as IDNA2003's nameprep (RFC 3491) reads
// it: the characters of RFC 3454 table B.1 are deleted, the rest are
// case mapped, and the result is normalized to NFKC.
func idna2003Name(name string) string {
	var b strings.Builder
	for _, r := range name {
		if slices.Contains(idna2003Deleted, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return norm.NFKC.String(b.String())
}

// validateIDNA2003Mapping verifies that suffixes, wildcards and
// wildcard exceptions name the same domain under IDNA2003 as they do
// under the IDNA2008 processing in package domain.
//
// Two kinds of character that nameprep still maps are left alone by
// non-transitional UTS #46: U+1806, which table B.1 deletes, so
// "ab<U+1806>.example" becomes "ab.example"; and the uppercase
// Cherokee letters U+13A0 to U+13F5, which UTS #46 keeps unmapped so
// that labels registered before Unicode 8.0 added the lowercase
// Cherokee block stay valid, while nameprep lowercases them into
// that block. A rule containing one of them names one domain to the
// _psl TXT and security.txt checks, which both use the IDNA2008
// A-label, and another to consumers that convert rules with Python's
// IDNA2003 codec, among them Firefox's prepare_tlds.py and libpsl's
// psl-make-dafsa.
//
// validateIDNADeviations reports the same hazard for the UTS #46
// deviation characters. Comparing the mapped name rather than
// listing characters covers the rest of the divergence, and does not
// need revisiting when Unicode assigns more case mappings.
func validateIDNA2003Mapping(block Block) (errs []error) {
	for _, suffix := range BlocksOfType[*Suffix](block) {
		if !suffix.Changed() {
			continue
		}
		name := suffix.Domain.String()
		if mapped := idna2003Name(name); mapped != name {
			errs = append(errs, ErrIDNA2003Mismatch{name, mapped, suffix})
		}
	}

	for _, wildcard := range BlocksOfType[*Wildcard](block) {
		if !wildcard.Changed() {
			continue
		}
		base := wildcard.Domain.String()
		if mapped := idna2003Name(base); mapped != base {
			errs = append(errs, ErrIDNA2003Mismatch{"*." + base, "*." + mapped, wildcard})
		}
		for _, exc := range wildcard.Exceptions {
			label := exc.String()
			if mapped := idna2003Name(label); mapped != label {
				errs = append(errs, ErrIDNA2003Mismatch{
					"!" + label + "." + base,
					"!" + mapped + "." + base,
					wildcard,
				})
			}
		}
	}

	return errs
}

// ValidateOnline runs online validations on a parsed PSL. Online
// validations are slower than offline validation, especially when
// checking the entire PSL. All online validations respect
// cancellation on the given context.
//
// If pr is non-zero, l is the PSL with pull request pr applied, and
// no pull request other than pr is fetched from Github.
func ValidateOnline(ctx context.Context, l *List, client *github.Repo, prHistory *githistory.History, pr int) (errs []error) {
	for _, section := range BlocksOfType[*Section](l) {
		if section.Name == "PRIVATE DOMAINS" {
			errs = append(errs, validateTXTRecords(ctx, section, client, prHistory, pr)...)
			httpClient := &http.Client{Timeout: 30 * time.Second}
			errs = append(errs, validateSecurityTxt(ctx, section, httpClient, time.Now())...)
			break
		}
	}
	return errs
}

const (
	// concurrentDNSRequests is the maximum number of in-flight TXT
	// lookups. This is primarily limited by the ability of the local
	// stub resolver and LAN resolver to absorb the traffic without
	// dropping packets. This is set very conservatively to avoid
	// false positives.
	concurrentDNSRequests = 10
	// concurrentGithubRequests is the maximum number of in-flight
	// Github API requests. This is limited to avoid tripping Github
	// DoS protections. Github seems to have made their rate limits
	// more aggressive recently, so we stick to something very slow.
	concurrentGithubRequests = 10

	// txtRecordPrefix is the prefix of valid _psl TXT records.
	txtRecordPrefix = "https://github.com/publicsuffix/list/pull/"
)

// prExpected is the set of changed suffixes we expect to see in a
// particular PR, given TXT record information.
type prExpected struct {
	// suffixes maps a domain string (Suffix.Domain.String()) to the
	// Suffix entry in the PSL that's being validated.
	suffixes map[string]*Suffix
	// wildcards maps a wildcard domain (Wildcard.Domain.String()) to
	// the Wildcard entry in the PSL that's being validated.
	wildcards map[string]*Wildcard
}

// txtRecordChecker is the in-flight state for validateTXTRecords.
type txtRecordChecker struct {
	// ctx is the parent context for the validation. In-flight
	// validation should abort if this context gets canceled
	// (e.g. user hit ctrl+c, or timeout was reached)
	ctx context.Context

	// gh is the Github API client used to look up PRs and commits.
	gh *github.Repo
	// resolver is the DNS resolver used to do TXT lookups.
	resolver net.Resolver
	// pr is the pull request being checked, or 0 if none.
	pr int

	// errs accumulates the TXT validation errors discovered during
	// the checking process.
	errs []error

	// prExpected records what changes we expect to see in PRs, based
	// on TXT lookups. For example, if a TXT lookup for _psl.foo.com
	// points to PR 123, this map will have an entry for 123 ->
	// {suffixes: [foo.com]}, meaning if we look at PR 123 on github,
	// we want to see a change for foo.com.
	prExpected map[int]*prExpected

	hist *githistory.History
}

// validateTXTRecords checks the TXT records of all Suffix and
// Wildcard blocks found under b.
func validateTXTRecords(ctx context.Context, b Block, client *github.Repo, prHistory *githistory.History, pr int) (errs []error) {
	checker := txtRecordChecker{
		ctx:        ctx,
		prExpected: map[int]*prExpected{},
		gh:         client,
		pr:         pr,
		hist:       prHistory,
	}

	// TXT checking happens in two phases: first, look up all TXT
	// records and construct a map of suffix<>github PR map (and
	// record errors for missing/malformed records, of course).
	//
	// Then, check the Github PRs and verify that they are changing
	// the expected domains. We do this so that someone cannot point
	// their TXT record to some random PR and pass our validation
	// check, the PR must be changing the correct suffix(es).
	//
	// Both TXT lookups and PR verification are parallelized. This
	// complicates the code below slightly due to the use of
	// taskgroup, but it results in a 10-100x speedup compared to
	// serialized verification.

	// TXT record checking. The checkTXT function (below) is the
	// parallel part of the process, processLookupResult collects the
	// results/errors.
	group, start := taskgroup.New(nil).Limit(concurrentDNSRequests)
	collect := taskgroup.Gather(start, checker.processLookupResult)

	for _, suf := range BlocksOfType[*Suffix](b) {
		if !suf.Changed() || exemptFromTXT(suf) {
			continue
		}
		collect.Run(func() txtResult { return checker.checkTXT(suf, suf.Domain) })
	}
	for _, wild := range BlocksOfType[*Wildcard](b) {
		if !wild.Changed() || exemptFromTXT(wild) {
			continue
		}
		collect.Run(func() txtResult { return checker.checkTXT(wild, wild.Domain) })
	}

	group.Wait()

	// PR verification. Now that TXT lookups are complete,
	// checker.prExpected has a list of PRs, and the list of changes
	// we want to see in each PR. The checkPR function is the parallel
	// part and does all the work, the collector just concats all the
	// validation errors together.
	group, start = taskgroup.New(nil).Limit(concurrentGithubRequests)
	collectPR := taskgroup.Gather(start, func(errs []error) {
		checker.errs = append(checker.errs, errs...)
	})

	for prNum, info := range checker.prExpected {
		collectPR.Run(func() []error { return checker.checkPR(prNum, info) })
	}
	group.Wait()

	return checker.errs
}

// txtResult is the result of one DNS TXT lookup.
type txtResult struct {
	// Block is the Suffix or Wildcard that this lookup is for. We
	// track it here because we need it to provide context in
	// validation errors that could happen in future.
	Block
	// prs is the list of PR numbers that were found in TXT records.
	prs []int
	// err is the DNS lookup error we got, or nil if the query
	// succeeded.
	err error
}

// checkTXT checks the _psl TXT record for one domain.
func (c *txtRecordChecker) checkTXT(block Block, domain domain.Name) txtResult {
	log.Printf("Checking TXT for _psl.%s", domain.String())
	// The trailing dot is to prevent search path expansion.
	res, err := c.resolver.LookupTXT(c.ctx, "_psl."+domain.ASCIIString()+".")
	if err != nil {
		return txtResult{
			Block: block,
			err:   err,
		}
	}
	return txtResult{
		Block: block,
		prs:   extractPSLRecords(res),
	}
}

// extractPSLRecords extracts github PR numbers from raw TXT
// records. TXT records which do not match the required PSL record
// format (e.g. SPF records, DKIM records, other unrelated
// verification records) are ignored.
func extractPSLRecords(txts []string) []int {
	// You might think that since we put PSL records under
	// _psl.<domain>, we would only see well formed PSL
	// records. However, a large number of domains return SPF and
	// other "well known" TXT records types as well, probably because
	// their DNS server is hardcoded to return those for all TXT
	// query. So, we have to gracefully ignore "malformed" TXT records
	// here.
	var ret []int
	for _, txt := range txts {
		if !strings.HasPrefix(txt, txtRecordPrefix) {
			continue
		}
		for _, f := range strings.Fields(strings.TrimSpace(txt)) {
			prStr, ok := strings.CutPrefix(f, txtRecordPrefix)
			if !ok {
				continue
			}
			prNum, err := strconv.Atoi(prStr)
			if err != nil {
				continue
			}

			if prNum == 0 {
				// At least one _psl record points to a bogus PR
				// number 0. Presumably this was a placeholder that
				// was never updated. Treat it identically to other
				// missing/malformed records.
				continue
			}

			// Apply special cases where the PR listed in DNS is not
			// quite right, but due to procedural issues on the PSL
			// side rather than suffix owner error. See exceptions.go
			// for more explanation.
			prNum = adjustTXTPR(prNum)

			ret = append(ret, prNum)
		}
	}
	return ret
}

// processLookupResult updates the record checker's state with the
// information in the given txtResult.
func (c *txtRecordChecker) processLookupResult(res txtResult) {
	var dnsErr *net.DNSError
	if errors.As(res.err, &dnsErr) {
		if dnsErr.IsNotFound {
			// DNS server returned NXDOMAIN. Use a specific error for
			// that.
			c.errs = append(c.errs, ErrMissingTXTRecord{res.Block})
		} else {
			// Other DNS errors, e.g. SERVFAIL or REFUSED.
			c.errs = append(c.errs, ErrTXTCheckFailure{res.Block, res.err})
		}
		return
	} else if res.err != nil {
		// Other non-DNS errors, e.g. timeout or "no route to host".
		c.errs = append(c.errs, ErrTXTCheckFailure{res.Block, res.err})
		return
	}
	if len(res.prs) == 0 {
		// _psl.<domain> has TXT records, but none of them look like
		// valid PSL records. Behave the same as NXDOMAIN.
		c.errs = append(c.errs, ErrMissingTXTRecord{res.Block})
		return
	}
	if prs := slices.Compact(slices.Sorted(slices.Values(res.prs))); len(prs) > 1 {
		c.errs = append(c.errs, ErrTXTRecordMultiplePRs{res.Block, prs})
		return
	}
	for _, prNum := range res.prs {
		// Found some PRs for this suffix, record them in preparation
		// for PR validation.
		inf := c.prInfo(prNum)
		switch v := res.Block.(type) {
		case *Suffix:
			inf.suffixes[v.Domain.String()] = v
		case *Wildcard:
			inf.wildcards[v.Domain.String()] = v
		default:
			panic("unexpected AST node")
		}
	}
}

func (c *txtRecordChecker) getPRPSLs(prNum int) (before, after []byte, err error) {
	if c.hist != nil {
		if inf, ok := c.hist.PRs[prNum]; ok {
			before, err = githistory.GetPSL(c.hist.GitPath, inf.ParentHash)
			if err != nil {
				return nil, nil, err
			}
			after, err = githistory.GetPSL(".", inf.CommitHash)
			if err != nil {
				return nil, nil, err
			}
			return before, after, nil
		}
	}
	if c.pr != 0 && prNum != c.pr {
		return nil, nil, fmt.Errorf("not fetching PR %d from Github, only PR %d and merged PRs are checked", prNum, c.pr)
	}

	return c.gh.PSLForPullRequest(c.ctx, prNum)
}

// checkPRs looks up the given Github PR, and verifies that it changes
// all the suffixes and wildcards provided in info.
func (c *txtRecordChecker) checkPR(prNum int, info *prExpected) []error {
	log.Printf("Checking PR %d", prNum)

	// Some PRs have broken state in Github, the API returns nonsense
	// information. These cases were verified manually and recorded in
	// exceptions.go, so we skip those checks to avoid spurious
	// errors.
	for _, suf := range info.suffixes {
		if acceptPRForDomain(suf.Domain, prNum) {
			delete(info.suffixes, suf.Domain.String())
		}
	}
	if len(info.suffixes) == 0 && len(info.wildcards) == 0 {
		return nil
	}

	var ret []error

	beforeBs, afterBs, err := c.getPRPSLs(prNum)
	if err != nil {
		for _, suf := range info.suffixes {
			ret = append(ret, ErrTXTCheckFailure{suf, err})
		}
		for _, wild := range info.wildcards {
			ret = append(ret, ErrTXTCheckFailure{wild, err})
		}
		return ret
	}

	before, _ := Parse(beforeBs)
	after, _ := Parse(afterBs)
	after.SetBaseVersion(before, true)

	// Look at the changed suffixes/wildcards in the PR, and remove
	// those from info. At the end of this, info is either empty (no
	// issues, we found all the suffixes we wanted in the correct PR),
	// or has leftover suffixes (validation error: a TXT record
	// references an unrelated PR).
	for _, suf := range BlocksOfType[*Suffix](after) {
		if !suf.Changed() {
			continue
		}

		// delete is a no-op if the key doesn't exist, so we can do
		// the deletion unconditionally.
		delete(info.suffixes, suf.Domain.String())
	}

	for _, wild := range BlocksOfType[*Wildcard](after) {
		if !wild.Changed() {
			continue
		}

		delete(info.wildcards, wild.Domain.String())
	}

	// Anything left over now is a validation error.
	for _, suf := range info.suffixes {
		ret = append(ret, ErrTXTRecordMismatch{suf, prNum})
	}
	for _, wild := range info.wildcards {
		ret = append(ret, ErrTXTRecordMismatch{wild, prNum})
	}
	return ret
}

// prInfo is a helper to get-or-create c.prExpected[pr].
func (c *txtRecordChecker) prInfo(pr int) *prExpected {
	if ret, ok := c.prExpected[pr]; ok {
		return ret
	}
	ret := &prExpected{
		suffixes:  map[string]*Suffix{},
		wildcards: map[string]*Wildcard{},
	}
	c.prExpected[pr] = ret
	return ret
}
