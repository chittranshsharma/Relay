// Package crm implements the local simulator's scoped evidence protocol.
package crm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/chittranshsharma/Relay/internal/relay"
)

type Client struct{ base string }

func New(base string) Client { return Client{base} }

var httpClient = &http.Client{
	Timeout:       2 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (c Client) Create(ctx context.Context, a relay.Attempt) (relay.Evidence, error) {
	return c.request(ctx, http.MethodPost, a)
}

func (c Client) Lookup(ctx context.Context, a relay.Attempt) (relay.Evidence, error) {
	return c.request(ctx, http.MethodGet, a)
}

func (c Client) request(ctx context.Context, method string, a relay.Attempt) (relay.Evidence, error) {
	var empty relay.Evidence
	u, err := url.Parse(c.base)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil ||
		!relay.ValidID(a.Tenant) || !relay.ValidID(a.Lead) || !relay.ValidID(a.Token) {
		return empty, errors.New("invalid local CRM request")
	}
	path := "/create/" + a.Tenant + "/" + a.Lead + "/" + a.Token
	u.Path = path
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return empty, err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return empty, err
	}
	defer res.Body.Close()
	invalid := errors.New("invalid CRM evidence")
	if res.StatusCode != 200 {
		return empty, invalid
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 513))
	if err != nil || len(body) > 512 {
		return empty, invalid
	}
	// Exact echo prevents confusing another attempt's result with this one.
	fields := strings.Split(string(body), " ")
	if len(fields) != 4 || fields[0] != path ||
		(fields[1] != "current" && fields[1] != "lagging") ||
		(fields[2] != "settled" && fields[2] != "pending") {
		return empty, invalid
	}
	n, err := strconv.ParseUint(fields[3], 10, 31)
	if err != nil {
		return empty, invalid
	}
	return relay.Evidence{Authoritative: fields[1] == "current", Settled: fields[2] == "settled", Matches: int(n)}, nil
}
