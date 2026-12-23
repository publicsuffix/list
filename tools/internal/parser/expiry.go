package parser

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/likexian/whois"
	whoisparser "github.com/likexian/whois-parser"
	"github.com/openrdap/rdap"
	"github.com/publicsuffix/list/tools/internal/domain"
)

// unlistedRDAPServers are the RDAP servers of TLDs that publish
// expiration dates, but are missing from the IANA bootstrap file.
var unlistedRDAPServers = map[string]string{
	"co": "https://rdap.registry.co/co",
	"io": "https://rdap.identitydigital.services/rdap",
	"me": "https://rdap.identitydigital.services/rdap",
	"us": "https://rdap.nic.us",
}

// lookupTimeout is the timeout of each query for an expiration date.
const lookupTimeout = 5 * time.Second

var errNoExpiry = errors.New("no expiration date published")

// ValidateDomainExpiry checks that the registrable domains of all
// organizations changed in the PRIVATE section expire at least two
// years from now. Any change, including to comments, causes all domains
// of the organization to be checked.
//
// The check is opportunistic: a domain whose expiration date cannot be
// determined is not an error, but makes confirmed false. confirmed is
// true if every domain that isn't exempt was found to comply.
func ValidateDomainExpiry(ctx context.Context, l *List) (errs []error, confirmed bool) {
	// Lookups are sequential, to stay below the rate limits of
	// registries. Give up on what's left when this takes too long.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	client := &rdap.Client{}
	return validateDomainExpiry(l, time.Now(), func(dom domain.Name) (time.Time, error) {
		return fetchDomainExpiry(ctx, client, dom)
	})
}

func validateDomainExpiry(l *List, now time.Time, fetch func(domain.Name) (time.Time, error)) (errs []error, confirmed bool) {
	// Some registries only publish dates, or times in their own timezone,
	// so compare whole days.
	minExpiry := now.UTC().Truncate(24*time.Hour).AddDate(2, 0, 0)

	confirmed = true
	for _, dom := range changedRegistrableDomains(l) {
		if exemptFromExpiry(dom) {
			continue
		}
		log.Printf("Checking expiration date of %s", dom)
		expiry, err := fetch(dom)
		if err != nil {
			log.Printf("Skipping expiration date of %s: %v", dom, err)
			confirmed = false
		} else if expiry.Before(minExpiry) {
			errs = append(errs, ErrDomainExpiresSoon{dom, expiry})
		}
	}
	return errs, confirmed && len(errs) == 0
}

// changedRegistrableDomains returns the deduplicated registrable
// domains of all organizations in the PRIVATE section whose blocks have
// changed. A registrable domain is one label longer than its public
// suffix in the ICANN section.
func changedRegistrableDomains(l *List) []domain.Name {
	icann := &List{}
	var orgs [][]Block
	for _, section := range BlocksOfType[*Section](l) {
		switch section.Name {
		case "ICANN DOMAINS":
			icann.Blocks = append(icann.Blocks, section)
		case "PRIVATE DOMAINS":
			orgs = append(orgs, groupByOrganization(section)...)
		}
	}

	var ret []domain.Name
	add := func(suffix domain.Name) {
		// RegisteredDomain is slow, avoid it for the many suffixes
		// that share a registrable domain.
		for _, dom := range ret {
			if _, ok := suffix.CutSuffix(dom); ok || suffix.Equal(dom) {
				return
			}
		}
		if dom, ok := icann.RegisteredDomain(suffix); ok {
			ret = append(ret, dom)
		}
	}
	for _, org := range orgs {
		if !slices.ContainsFunc(org, Block.Changed) {
			continue
		}
		for _, suf := range BlocksOfType[*Suffix](&List{Blocks: org}) {
			add(suf.Domain)
		}
		for _, wild := range BlocksOfType[*Wildcard](&List{Blocks: org}) {
			add(wild.Domain)
		}
	}
	return ret
}

// groupByOrganization splits the blocks of section by the organization
// they belong to. That is one block each, except for the Amazon group.
func groupByOrganization(section *Section) [][]Block {
	var ret [][]Block
	inAmazonGroup := false
	for _, block := range section.Blocks {
		if inAmazonGroup {
			ret[len(ret)-1] = append(ret[len(ret)-1], block)
		} else {
			ret = append(ret, []Block{block})
		}
		if comment, ok := block.(*Comment); ok {
			if strings.Contains(comment.Text[0], amazonGroupStart) {
				inAmazonGroup = true
			} else if strings.Contains(comment.Text[0], amazonGroupEnd) {
				inAmazonGroup = false
			}
		}
	}
	return ret
}

// fetchDomainExpiry returns the expiration date of dom, according to
// its registry. It uses RDAP, and falls back to WHOIS if that fails.
func fetchDomainExpiry(ctx context.Context, client *rdap.Client, dom domain.Name) (time.Time, error) {
	expiry, rdapErr := fetchRDAPExpiry(ctx, client, dom)
	if rdapErr == nil {
		return expiry, nil
	}
	// The WHOIS client doesn't support contexts.
	if ctx.Err() != nil {
		return time.Time{}, ctx.Err()
	}
	expiry, whoisErr := fetchWHOISExpiry(dom)
	if whoisErr != nil {
		return time.Time{}, fmt.Errorf("RDAP: %w, WHOIS: %w", rdapErr, whoisErr)
	}
	return expiry, nil
}

// fetchRDAPExpiry returns the expiration date of dom, according to the
// RDAP server of its registry.
func fetchRDAPExpiry(ctx context.Context, client *rdap.Client, dom domain.Name) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	req := rdap.NewDomainRequest(dom.ASCIIString()).WithContext(ctx)
	if server, ok := unlistedRDAPServers[tld(dom)]; ok {
		u, err := url.Parse(server)
		if err != nil {
			return time.Time{}, err
		}
		req = req.WithServer(u)
	}
	resp, err := client.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	if info, ok := resp.Object.(*rdap.Domain); ok {
		for _, event := range info.Events {
			if event.Action == "expiration" && len(event.Date) >= len(time.DateOnly) {
				return time.Parse(time.DateOnly, event.Date[:len(time.DateOnly)])
			}
		}
	}
	return time.Time{}, errNoExpiry
}

// fetchWHOISExpiry returns the expiration date of dom, according to the
// WHOIS server of its registry.
func fetchWHOISExpiry(dom domain.Name) (time.Time, error) {
	client := whois.NewClient().
		SetDialer(&net.Dialer{Timeout: lookupTimeout}).
		SetTimeout(lookupTimeout).
		SetDisableReferral(true) // Only ask the registry, not the registrar.
	text, err := client.Whois(dom.ASCIIString())
	if err != nil {
		return time.Time{}, err
	}
	return parseWHOISExpiry(text)
}

// parseWHOISExpiry returns the expiration date in a WHOIS response.
func parseWHOISExpiry(text string) (time.Time, error) {
	info, err := whoisparser.Parse(text)
	if err != nil {
		return time.Time{}, err
	}
	// The parser accepts dates without a year, and returns year 0.
	if info.Domain == nil || info.Domain.ExpirationDateInTime == nil || info.Domain.ExpirationDateInTime.Year() == 0 {
		return time.Time{}, errNoExpiry
	}
	return info.Domain.ExpirationDateInTime.UTC().Truncate(24 * time.Hour), nil
}

// tld returns the rightmost label of dom.
func tld(dom domain.Name) string {
	labels := dom.Labels()
	return labels[len(labels)-1].String()
}
