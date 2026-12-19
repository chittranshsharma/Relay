package relay

import "context"

type Attempt struct {
	Tenant, Lead, Token string
	Number              int
	Lease               string
	Recover             bool
}

type Resolution struct {
	Decision Decision
	Source   string
	Evidence Evidence
}

type Ledger interface {
	Take(context.Context, string) (Attempt, bool, error)
	Claim(context.Context, string, string) (Attempt, bool, error)
	Pending(context.Context, string, string) (Attempt, bool, error)
	Resolve(context.Context, Attempt, Resolution) error
}

type Provider interface {
	LookupProvider
	Create(context.Context, Attempt) (Evidence, error)
}

type Worker struct {
	Ledger   Ledger
	Provider Provider
}

// Send handles at most one ready action. Missing proof leaves the committed
// intent uncertain, even if the HTTP client never received a response.
func (w Worker) Send(ctx context.Context, tenant, lead string) error {
	a, ok, err := w.Ledger.Claim(ctx, tenant, lead)
	if err != nil || !ok {
		return err
	}
	return w.create(ctx, a)
}

func (w Worker) create(ctx context.Context, a Attempt) error {
	e, err := w.Provider.Create(ctx, a)
	if err != nil || Decide(e) != Done {
		// A provider timeout is an expected fault. Return the caller's
		// cancellation if any. The CLI reads the state on a live context.
		return ctx.Err()
	}
	return w.Ledger.Resolve(ctx, a, Resolution{Done, "create", e})
}

// Recover never sends. Even confirmed absence only enables a later Send.
func (w Worker) Recover(ctx context.Context, tenant, lead string) error {
	a, ok, err := w.Ledger.Pending(ctx, tenant, lead)
	if err != nil || !ok {
		return err
	}
	return w.lookup(ctx, a)
}

func (w Worker) lookup(ctx context.Context, a Attempt) error {
	return w.Ledger.Resolve(ctx, a, verify(ctx, w.Provider, a))
}

type LookupProvider interface {
	Lookup(context.Context, Attempt) (Evidence, error)
}

func verify(ctx context.Context, p LookupProvider, a Attempt) Resolution {
	e, err := p.Lookup(ctx, a)
	if err != nil {
		return Resolution{Decision: Review, Source: "unavailable"}
	}
	decision := Decide(e)
	if decision == Retry && a.Number >= 2 {
		decision = Review
	}
	return Resolution{decision, "lookup", e}
}

// Step handles one due action. A takeover must only look up the old token.
func (w Worker) Step(ctx context.Context, tenant string) (string, bool, error) {
	if !ValidID(tenant) {
		return "", false, ErrInvalid
	}
	a, ok, err := w.Ledger.Take(ctx, tenant)
	if err != nil || !ok {
		return "", false, err
	}
	if err = ctx.Err(); err != nil {
		return a.Lead, true, err
	}
	if a.Recover {
		err = w.lookup(ctx, a)
	} else {
		err = w.create(ctx, a)
	}
	return a.Lead, true, err
}
