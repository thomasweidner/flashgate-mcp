// Package execution binds trusted requests to an effective policy and a
// selected execution backend. It does not know about MCP tools or native I/O.
package execution

import (
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
)

var (
	ErrDenied      = errors.New("execution denied")
	ErrUnsupported = errors.New("execution backend unavailable or unsupported")
	ErrMismatch    = errors.New("execution binding mismatch")
)

type Origin string
type PrincipalID string
type GroupID string
type BackendID string
type Protocol string

const (
	InheritedSTDIO Origin    = "inherited-stdio"
	CurrentProcess BackendID = "current-process"
	ServiceAccount BackendID = "service-account"
	UserWorker     BackendID = "user-worker"
	MCP20251125    Protocol  = "2025-11-25"
	MCP20260728    Protocol  = "2026-07-28"
)

// Caller is the authenticated principal as seen by the trusted ingress.
// Groups are attributes for policy evaluation. Their presence grants no rights.
type Caller struct {
	id     PrincipalID
	domain string
	origin Origin
	groups []GroupID
}

func (c Caller) ID() PrincipalID   { return c.id }
func (c Caller) Origin() Origin    { return c.origin }
func (c Caller) Groups() []GroupID { return slices.Clone(c.groups) }

func (c Caller) samePrincipal(other Caller) bool {
	return c.id != "" && c.domain != "" && c.id == other.id && c.domain == other.domain
}

// Identity describes the account actually used by an execution backend.
// Binding distinguishes process, token or worker instances of the same account.
type Identity struct {
	Account PrincipalID
	Binding string
}

func (i Identity) valid() bool {
	return strings.TrimSpace(string(i.Account)) != "" && strings.TrimSpace(i.Binding) != ""
}

// Runtime represents one immutable policy/configuration generation. A new
// instance is required when the effective configuration is replaced.
type Runtime struct {
	generation  string
	next        atomic.Uint64
	host        *hostIdentity
	lease       lifetime
	authorities sync.Map // principalKey -> *principalAuthority
}

// The host lifetime survives policy replacement.
type hostIdentity struct{ lifetime }

type lifetime struct {
	gate   sync.RWMutex
	closed atomic.Bool
}

type principalKey struct {
	domain string
	id     PrincipalID
}

// Publication is per principal in a runtime generation. Requests retain
// their exact issued revision so a later compatible grant cannot revive them.
type principalAuthority struct {
	gate    sync.RWMutex
	current atomic.Pointer[authenticationRevision]
}

type authenticationRevision struct {
	authority *principalAuthority
	claims    atomic.Pointer[authenticationClaims]
}

type authenticationClaims struct {
	origin  Origin
	groups  []GroupID
	profile config.EffectiveProfile
}

func (c *authenticationClaims) match(s Session) bool {
	current, proposed := c.profile.Policy(), s.policy.profile.Policy()
	return c.origin == s.caller.origin && slices.Equal(c.groups, s.caller.groups) &&
		c.profile.ID() == s.policy.profile.ID() && current.Ceiling() == proposed.Ceiling() &&
		current.Grants().Equal(proposed.Grants()) && current.Selection().Identity() == proposed.Selection().Identity()
}

func (r *Runtime) principalAuthority(c Caller) *principalAuthority {
	key := principalKey{c.domain, c.id}
	if found, ok := r.authorities.Load(key); ok {
		return found.(*principalAuthority)
	}
	authority := new(principalAuthority)
	authority.current.Store(&authenticationRevision{authority: authority})
	found, _ := r.authorities.LoadOrStore(key, authority)
	return found.(*principalAuthority)
}

func (l *lifetime) close() bool {
	l.gate.Lock()
	defer l.gate.Unlock()
	return !l.closed.Swap(true)
}

func NewRuntime(generation string) (*Runtime, error) {
	if strings.TrimSpace(generation) == "" {
		return nil, ErrMismatch
	}
	return &Runtime{generation: generation, host: new(hostIdentity)}, nil
}

// ReplacePolicyGeneration retires this retained-action authority and starts
// a fresh generation in the same host. A retired generation cannot reactivate.
// The trusted host calls this at policy publication, after validating inputs.
func (r *Runtime) ReplacePolicyGeneration() (*Runtime, error) {
	if r == nil || r.host == nil {
		return nil, ErrMismatch
	}
	r.host.gate.RLock()
	defer r.host.gate.RUnlock()
	if r.host.closed.Load() || !r.lease.close() {
		return nil, ErrMismatch
	}
	return &Runtime{generation: rand.Text(), host: r.host}, nil
}

// EndRetainedAdmission closes this host, including any later generation.
func (r *Runtime) EndRetainedAdmission() {
	if r != nil && r.host != nil {
		r.host.close()
	}
}

// Session accepts requests from one trusted ingress, under one runtime.
type Session struct {
	runtime    *Runtime
	caller     Caller
	policy     *PolicyBinding
	connection *lifetime
	revision   *authenticationRevision
	retained   bool
}

// CloseConnection ends the lease shared by requests on this connection.
func (s Session) CloseConnection() {
	if s.connection != nil {
		s.connection.close()
	}
}

// RefreshConnection preserves the lease when the trusted ingress refreshes
// authentication and policy on the same live connection.
func (s Session) RefreshConnection(authenticated Session) (Session, error) {
	if s.runtime == nil || authenticated.runtime == nil || s.connection == nil || authenticated.connection == nil ||
		s.runtime.host != authenticated.runtime.host || !s.caller.samePrincipal(authenticated.caller) ||
		s.caller.origin != authenticated.caller.origin || s.connection.closed.Load() ||
		authenticated.connection.closed.Load() || authenticated.runtime.lease.closed.Load() {
		return Session{}, ErrMismatch
	}
	current, err := authenticated.PublishAuthority()
	if err != nil {
		return Session{}, err
	}
	current.connection = s.connection
	return current, nil
}

// PublishAuthority installs freshly authenticated claims and their assigned
// policy for retained admission on all connections of this principal. A
// publisher authenticated against a superseded revision cannot publish.
// Trusted ingress calls this outside any retained callback or domain guard.
func (s Session) PublishAuthority() (Session, error) {
	if s.runtime == nil || s.runtime.host == nil || s.connection == nil ||
		s.revision == nil || s.policy == nil || s.policy.runtime != s.runtime {
		return Session{}, ErrMismatch
	}
	r := s.runtime
	r.host.gate.RLock()
	defer r.host.gate.RUnlock()
	r.lease.gate.RLock()
	defer r.lease.gate.RUnlock()
	authority := s.revision.authority
	authority.gate.Lock()
	defer authority.gate.Unlock()
	s.connection.gate.RLock()
	defer s.connection.gate.RUnlock()
	if r.host.closed.Load() || r.lease.closed.Load() || s.connection.closed.Load() ||
		authority.current.Load() != s.revision {
		return Session{}, ErrMismatch
	}
	revision := &authenticationRevision{authority: authority}
	revision.claims.Store(s.authenticationClaims())
	authority.current.Store(revision)
	s.revision = revision
	s.retained = true
	return s, nil
}

// PolicyBinding is an immutable policy selection in one runtime. The trusted
// ingress assigns it after authentication. Equal grants do not identify a binding.
type PolicyBinding struct {
	runtime *Runtime
	profile config.EffectiveProfile
}

func NewPolicyBinding(runtime *Runtime, profile config.EffectiveProfile) (*PolicyBinding, error) {
	if runtime == nil || runtime.generation == "" || profile.ID() == "" {
		return nil, ErrMismatch
	}
	return &PolicyBinding{runtime: runtime, profile: profile}, nil
}

func (s Session) WithPolicy(policy *PolicyBinding) (Session, error) {
	if policy == nil || policy.runtime == nil || policy.runtime != s.runtime || s.policy != nil ||
		s.caller.ID() == "" || s.revision == nil {
		return Session{}, ErrMismatch
	}
	s.policy = policy
	if s.revision.claims.Load() == nil {
		s.revision.claims.CompareAndSwap(nil, s.authenticationClaims())
	}
	s.retained = s.revision.claims.Load().match(s)
	return s, nil
}

func (s Session) authenticationClaims() *authenticationClaims {
	return &authenticationClaims{origin: s.caller.origin, groups: s.caller.groups, profile: s.policy.profile}
}

func newSession(runtime *Runtime, id PrincipalID, origin Origin, groups []GroupID) (Session, error) {
	if runtime == nil || runtime.generation == "" || strings.TrimSpace(string(id)) == "" || origin != InheritedSTDIO {
		return Session{}, ErrMismatch
	}
	groups = slices.Clone(groups)
	for _, group := range groups {
		if strings.TrimSpace(string(group)) == "" {
			return Session{}, ErrMismatch
		}
	}
	slices.Sort(groups)
	caller := Caller{
		id: id, domain: "local-os", origin: origin, groups: slices.Compact(groups),
	}
	authority := runtime.principalAuthority(caller)
	return Session{runtime: runtime, connection: new(lifetime), caller: caller,
		revision: authority.current.Load()}, nil
}

// BindDirectSTDIO derives the direct caller and backend account from the
// inherited process credentials. It does not authenticate a user in a payload.
func BindDirectSTDIO(runtime *Runtime) (Session, Identity, error) {
	identity, groups, err := currentProcess(true)
	if err != nil {
		return Session{}, Identity{}, ErrUnsupported
	}
	session, err := newSession(runtime, identity.Account, InheritedSTDIO, groups)
	return session, identity, err
}

// CheckCurrentProcess verifies the identity binding at native dispatch.
func CheckCurrentProcess(expected Identity) error {
	identity, _, err := currentProcess(false)
	if err != nil || !expected.valid() || identity != expected {
		return ErrMismatch
	}
	return nil
}

// Request is immutable. Its server-assigned number is unique in the runtime
// and also serves as the correlation ID. The wire ID is only for MCP framing.
type Request struct {
	session     Session
	correlation uint64
	protocol    Protocol
	diagnostic  bool
	resultBytes int64
	invocation  *catalogInvocationBinding
}

func (s Session) Request(protocol Protocol, resultBytes int64) (Request, error) {
	if s.runtime == nil || (protocol != MCP20251125 && protocol != MCP20260728) {
		return Request{}, ErrMismatch
	}
	return Request{session: s, correlation: s.runtime.next.Add(1), protocol: protocol, resultBytes: resultBytes}, nil
}

// DiagnosticRequest binds a local call to the existing session without
// claiming a wire revision. Only a trusted, policy-bound adapter can use it.
func (s Session) DiagnosticRequest(resultBytes int64) (Request, error) {
	if s.runtime == nil || s.policy == nil || resultBytes <= 0 {
		return Request{}, ErrMismatch
	}
	return Request{session: s, correlation: s.runtime.next.Add(1), diagnostic: true, resultBytes: resultBytes}, nil
}

func (r Request) Caller() Caller      { return r.session.caller }
func (r Request) Correlation() uint64 { return r.correlation }
func (r Request) Protocol() Protocol  { return r.protocol }
func (r Request) ResultBytes() int64  { return r.resultBytes }
