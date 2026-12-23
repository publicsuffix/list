package parser

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/publicsuffix/list/tools/internal/domain"
	"golang.org/x/net/dns/dnsmessage"
)

func TestFindBlockedDomains(t *testing.T) {
	// answers of a resolver to successive queries. The last one repeats.
	// Queries without any answers find a record.
	type answers []string
	const found, none, failure = "found", "none", "failure"

	tests := []struct {
		name string
		// answers are keyed by "<resolver> <domain>", where
		// the resolver is "unfiltered" for all unfilteredResolvers.
		answers map[string]answers
		want    []string
	}{
		{
			name: "not_blocked",
		},
		{
			name: "blocked",
			answers: map[string]answers{
				"Quad9 foo.com":   {none},
				"CERT-EE foo.com": {none},
			},
			want: []string{"domain foo.com is blocked by security DNS resolvers: Quad9, CERT-EE"},
		},
		{
			name: "multiple_domains",
			answers: map[string]answers{
				"Quad9 foo.com":   {none},
				"CERT-EE foo.com": {none},
				"SWITCH bar.com":  {none},
				"CERT-EE bar.com": {none},
			},
			want: []string{
				"domain foo.com is blocked by security DNS resolvers: Quad9, CERT-EE",
				"domain bar.com is blocked by security DNS resolvers: SWITCH, CERT-EE",
			},
		},
		{
			name: "blocked_by_one_resolver",
			answers: map[string]answers{
				"Quad9 foo.com":   {none},
				"CERT-EE bar.com": {none},
			},
		},
		{
			name: "resolver_fails",
			answers: map[string]answers{
				"Quad9 foo.com":   {failure},
				"CERT-EE foo.com": {none},
			},
		},
		{
			name: "block_not_confirmed",
			answers: map[string]answers{
				"Quad9 foo.com":   {none, found},
				"CERT-EE foo.com": {none},
			},
		},
		{
			name: "resolver_refuses_everything",
			answers: map[string]answers{
				"Quad9 foo.com":     {none},
				"Quad9 example.com": {none},
				"CERT-EE foo.com":   {none},
			},
		},
		{
			name: "domain_does_not_resolve",
			answers: map[string]answers{
				"unfiltered foo.com": {none},
				"Quad9 foo.com":      {none},
				"CERT-EE foo.com":    {none},
			},
		},
		{
			name: "unfiltered_resolvers_recover",
			answers: map[string]answers{
				"unfiltered foo.com": {failure, failure, failure, found},
				"Quad9 foo.com":      {none},
				"CERT-EE foo.com":    {none},
			},
			want: []string{"domain foo.com is blocked by security DNS resolvers: Quad9, CERT-EE"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			useTestResolvers(t, func(w http.ResponseWriter, resolver, name string) {
				mu.Lock()
				defer mu.Unlock()
				key := resolver + " " + name
				answer := found
				if queue := tc.answers[key]; len(queue) > 0 {
					answer = queue[0]
					if len(queue) > 1 {
						tc.answers[key] = queue[1:]
					}
				}
				var response dnsmessage.Message
				switch answer {
				case failure:
					w.WriteHeader(http.StatusInternalServerError)
					return
				case found:
					response.Answers = []dnsmessage.Resource{{
						Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(name + "."), Class: dnsmessage.ClassINET},
						Body:   &dnsmessage.NSResource{NS: dnsmessage.MustNewName("ns1.example.net.")},
					}}
				}
				body, err := response.Pack()
				if err != nil {
					t.Error(err)
				}
				w.Write(body)
			})

			doms := []domain.Name{mustParseDomain("foo.com"), mustParseDomain("bar.com")}
			var got []string
			for _, blocked := range findBlockedDomains(context.Background(), doms) {
				got = append(got, blocked.String())
			}
			checkDiff(t, "findBlockedDomains", got, tc.want)
		})
	}
}

// useTestResolvers sends the queries for all resolvers to handle for the
// duration of the test. The resolver is "unfiltered" for all
// unfilteredResolvers.
func useTestResolvers(t *testing.T, handle func(w http.ResponseWriter, resolver, name string)) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		var msg dnsmessage.Message
		if err := msg.Unpack(body); err != nil || len(msg.Questions) != 1 {
			t.Errorf("invalid DNS query %q: %v", body, err)
			return
		}
		handle(w, r.URL.Query().Get("resolver"), strings.TrimSuffix(msg.Questions[0].Name.String(), "."))
	}))
	t.Cleanup(server.Close)

	oldUnfiltered, oldSecurity := unfilteredResolvers, securityResolvers
	t.Cleanup(func() { unfilteredResolvers, securityResolvers = oldUnfiltered, oldSecurity })
	unfilteredResolvers = slices.Clone(oldUnfiltered)
	for i := range unfilteredResolvers {
		unfilteredResolvers[i].URL = server.URL + "?resolver=unfiltered"
	}
	securityResolvers = slices.Clone(oldSecurity)
	for i, resolver := range securityResolvers {
		securityResolvers[i].URL = server.URL + "?resolver=" + url.QueryEscape(resolver.Name)
	}
}

func TestChangedContactDomains(t *testing.T) {
	const psl = `// ===BEGIN ICANN DOMAINS===

// com : https://registry.com
com

// uk : https://registry.com
co.uk

// ===END ICANN DOMAINS===
// ===BEGIN PRIVATE DOMAINS===

// Changed : https://www.Website.co.uk:8080/about
// Submitted by Someone <old@mail.example.com> and Other <other@second.com>
suffix.com

// Unchanged : https://unchanged.com
// Submitted by Someone <someone@unchanged.com>
unchanged.com

// ===END PRIVATE DOMAINS===
`
	before, _ := Parse([]byte(psl))
	after, _ := Parse([]byte(strings.Replace(psl, "old@", "new@", 1)))
	after.SetBaseVersion(before, true)

	var got []string
	for _, dom := range changedContactDomains(after) {
		got = append(got, dom.String())
	}
	checkDiff(t, "changedContactDomains", got, []string{"website.co.uk", "example.com", "second.com"})
}

func TestQueryDNS(t *testing.T) {
	name := dnsmessage.MustNewName("foo.com.")
	record := func(body dnsmessage.ResourceBody) []dnsmessage.Resource {
		return []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET},
			Body:   body,
		}}
	}
	ns := record(&dnsmessage.NSResource{NS: dnsmessage.MustNewName("ns1.foo.com.")})

	tests := []struct {
		name       string
		httpStatus int
		response   dnsmessage.Message
		want       bool
		wantErr    bool
	}{
		{name: "ns", response: dnsmessage.Message{Answers: ns}, want: true},
		{name: "no_records", response: dnsmessage.Message{}},
		{name: "nxdomain", response: dnsmessage.Message{Header: dnsmessage.Header{RCode: dnsmessage.RCodeNameError}}},
		{name: "refused", response: dnsmessage.Message{Header: dnsmessage.Header{RCode: dnsmessage.RCodeRefused}}},
		{name: "landing_page", response: dnsmessage.Message{Answers: record(&dnsmessage.CNAMEResource{CNAME: name})}},
		{name: "ip_address_as_ns", response: dnsmessage.Message{Answers: record(&dnsmessage.NSResource{NS: dnsmessage.MustNewName("192.0.2.1.")})}},
		{name: "server_failure", response: dnsmessage.Message{Header: dnsmessage.Header{RCode: dnsmessage.RCodeServerFailure}}, wantErr: true},
		{name: "rate_limited", httpStatus: http.StatusForbidden, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.httpStatus != 0 {
					w.WriteHeader(tc.httpStatus)
					return
				}
				body, err := tc.response.Pack()
				if err != nil {
					t.Error(err)
				}
				w.Write(body)
			}))
			defer server.Close()

			got, err := queryDNS(context.Background(), dnsResolver{"Test", server.URL}, "foo.com")
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Errorf("queryDNS() = %v, %v, want %v, error: %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}
