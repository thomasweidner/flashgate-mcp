package execution

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

var stateReferenceEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

var (
	ErrInvalidStateReference = errors.New("invalid retained state reference")
	ErrStateAccessDenied     = fmt.Errorf("retained state action denied: %w", ErrDenied)
	ErrStateNotFound         = errors.New("retained state not found")
	errStateInvalid          = errors.New("retained state no longer valid")
	errStateUnauthorized     = errors.New("retained state action unauthorized")
)

// RetainedActionOutcome describes an admitted action whose result could not
// be returned. It conveys no backend error, object metadata or result bytes.
type RetainedActionOutcome uint8

const (
	RetainedBeforeEffect RetainedActionOutcome = iota
	RetainedEffectUncertain
	RetainedActionCompleted
)

type RetainedActionError struct {
	outcome RetainedActionOutcome
	cause   error
}

func (e *RetainedActionError) Outcome() RetainedActionOutcome { return e.outcome }

// Unwrap exposes only the standard cancellation or deadline sentinel.
func (e *RetainedActionError) Unwrap() error { return e.cause }

func (e *RetainedActionError) Error() string {
	switch e.outcome {
	case RetainedEffectUncertain:
		return "retained action effect uncertain"
	case RetainedActionCompleted:
		return "result unavailable after completed retained action"
	case RetainedBeforeEffect:
		switch e.cause {
		case context.Canceled:
			return "retained action cancelled before effect admission"
		case context.DeadlineExceeded:
			return "retained action timed out before effect admission"
		}
	}
	return "retained action failed before effect admission"
}

type retainedProgress struct {
	effectAdmitted atomic.Bool
	completed      bool
}

func (p *retainedProgress) failure(err error) error {
	outcome := RetainedBeforeEffect
	if p.completed {
		outcome = RetainedActionCompleted
	} else if p.effectAdmitted.Load() {
		outcome = RetainedEffectUncertain
	}
	var cause error
	switch {
	case errors.Is(err, context.Canceled):
		cause = context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		cause = context.DeadlineExceeded
	}
	return &RetainedActionError{outcome: outcome, cause: cause}
}

type StateOwnership uint8

const (
	PrincipalOwned StateOwnership = iota + 1
	ConnectionOwned
)

// StateContract describes one domain's retained object and lifetime rule.
// The trusted composition shares this immutable contract across compatible
// policy generations and uses a new contract for an incompatible change.
type StateContract struct {
	kind, lifetime string
	origin         OperationKey
	owner          StateOwnership
	actions        map[OperationKey]*StateAction
}

type StateActionSpec struct {
	Key       OperationKey
	Operands  []int
	Revisions []Protocol
}

func NewStateContract(kind, lifetime string, origin OperationKey, owner StateOwnership, specs ...StateActionSpec) (*StateContract, error) {
	if len(kind) == 0 || len(kind) > 24 || strings.TrimSpace(lifetime) == "" ||
		origin.Name == "" || origin.Variant == "" || len(specs) == 0 ||
		(owner != PrincipalOwned && owner != ConnectionOwned) {
		return nil, ErrMismatch
	}
	for _, c := range kind {
		if c < 'a' || c > 'z' {
			return nil, ErrMismatch
		}
	}
	contract := &StateContract{kind: kind, lifetime: lifetime, origin: origin, owner: owner,
		actions: make(map[OperationKey]*StateAction, len(specs))}
	for _, spec := range specs {
		if spec.Key == origin || contract.actions[spec.Key] != nil || !spec.valid() {
			return nil, ErrMismatch
		}
		contract.actions[spec.Key] = &StateAction{contract: contract, key: spec.Key, operands: slices.Clone(spec.Operands),
			revisions: slices.Clone(spec.Revisions)}
	}
	return contract, nil
}

func (c *StateContract) NewReference() string {
	var nonce [16]byte
	_, _ = rand.Read(nonce[:])
	return c.kind + "_" + stateReferenceEncoding.EncodeToString(nonce[:])
}

func (c *StateContract) validReference(reference string) bool {
	kind, token, ok := strings.Cut(reference, "_")
	if !ok || kind != c.kind || len(token) != 26 {
		return false
	}
	for _, char := range token {
		if (char < 'A' || char > 'Z') && (char < '2' || char > '7') {
			return false
		}
	}
	return true
}

// StateAction binds a declared later operation to a subset of the original
// operands in their original order. Its declaration owns the current rights.
type StateAction struct {
	contract  *StateContract
	key       OperationKey
	operands  []int
	revisions []Protocol
}

// Action returns the reviewed later action with its ordered projection.
func (c *StateContract) Action(key OperationKey) *StateAction {
	if c == nil {
		return nil
	}
	return c.actions[key]
}

func (s StateActionSpec) valid() bool {
	if s.Key.Name == "" || s.Key.Variant == "" {
		return false
	}
	prior := -1
	for _, operand := range s.Operands {
		if operand <= prior {
			return false
		}
		prior = operand
	}
	for _, revision := range s.Revisions {
		if revision != MCP20251125 && revision != MCP20260728 {
			return false
		}
	}
	return true
}

func (d Declaration) validStateRoute() bool {
	if d.Creates != nil && (d.Creates.origin != d.Key || d.Uses != nil) {
		return false
	}
	return d.Uses == nil || (d.Uses.contract.Action(d.Key) == d.Uses && len(d.Uses.operands) == len(d.Operands))
}

// StateScope is the original authority and subject, stored without the
// invocation, request context, payload, or live native proofs. Its policy
// snapshot is evidence and must never authorize a later action.
type StateScope struct {
	contract       *StateContract
	host           *hostIdentity
	connection     *lifetime
	caller         Caller
	profile        config.EffectiveProfile
	operation      capability.Operation
	resources      []StateOperand
	route          PolicyID
	backend        BackendID
	identity       Identity
	representation RepresentationID
	subject        string
	protocol       Protocol
	resultBytes    int64
	executionLimit time.Time
	original       audit.Reference
}

func (s StateScope) Subject() string               { return s.subject }
func (s StateScope) Resources() []StateOperand     { return slices.Clone(s.resources) }
func (s StateScope) Lifetime() string              { return s.contract.lifetime }
func (s StateScope) ExecutionDeadline() time.Time  { return s.executionLimit }
func (s StateScope) OriginatingResultBytes() int64 { return s.resultBytes }

func (s StateScope) OriginatingOperation() (OperationKey, capability.Operation) {
	return s.contract.origin, s.operation
}

// StateOperand is the immutable originating operand and its logical scope.
// The originating native proof is not kept alive by a retained binding.
type StateOperand struct {
	BoundResource
	scopeID string
}

func (o StateOperand) ScopeID() string { return o.scopeID }

type retainedResourceProof struct {
	native  Proof
	scopeID string
}

func (p retainedResourceProof) Revalidate() error {
	if p.native == nil {
		return nil
	}
	return p.native.Revalidate()
}

// BindRetainedResource attaches the trusted stable resource scope to a
// retained operand while preserving any native proof on the current operand.
// Ordinary dispatch needs no additional resource representation for state.
func BindRetainedResource(operand Resource, scopeID string) (Resource, error) {
	_, alreadyBound := operand.Proof.(retainedResourceProof)
	if alreadyBound || !validStateSubject(scopeID) || (operand.Kind == WorkingDirectory && operand.Proof == nil) {
		return Resource{}, ErrMismatch
	}
	operand.Proof = retainedResourceProof{native: operand.Proof, scopeID: scopeID}
	return operand, nil
}

// RetainedState is an attestation issued after authorized dispatch.
// Callers can store the opaque value but cannot populate its scope.
type RetainedState struct{ scope StateScope }

// PrivateStateKey is comparable for an in-process cache or subject index.
// A matching key provides neither current authorization nor fresh proof.
type PrivateStateKey struct {
	contract   *StateContract
	host       *hostIdentity
	connection *lifetime
	principal  PrincipalID
	domain     string
	subject    string
}

func (r *RetainedState) PrivateKey() PrivateStateKey {
	s := r.scope
	return PrivateStateKey{s.contract, s.host, s.connection, s.caller.id, s.caller.domain, s.subject}
}

// LookupKey derives the corresponding private index key from trusted ingress.
// Protected lookup still goes through DispatchRetained.
func (c *StateContract) LookupKey(request Request, subject string) (PrivateStateKey, error) {
	if c == nil || c.actions == nil || !validStateSubject(subject) ||
		!request.retainedAuthorityLive() || !request.session.policy.accepts(request) {
		return PrivateStateKey{}, ErrStateAccessDenied
	}
	s := request.session
	key := PrivateStateKey{contract: c, host: s.runtime.host, principal: s.caller.id, domain: s.caller.domain, subject: subject}
	if c.owner == ConnectionOwned {
		key.connection = s.connection
	}
	return key, nil
}

func validStateSubject(subject string) bool {
	return len(subject) <= 256 && strings.TrimSpace(subject) != ""
}

// StateSubject records a bounded domain identity and its separate execution
// deadline. The object owner applies its own live and terminal retention rules.
type StateSubject struct {
	ID                string
	ExecutionDeadline time.Time
}

// StateLease is obtained inside the owning domain's guarded lookup. Unlock
// releases its object guard. Validate proves the relevant subject, state
// validity, lifetime and native identity for this declared action. Domain
// callbacks run after authority acquisition and must not acquire or publish
// authority themselves. They must honor cancellation and finish within the
// operation's bounded admission window.
type StateLease[C any] struct {
	State    *RetainedState
	Command  C
	Validate func(context.Context, StateScope) error
	Unlock   func()
}

func (r Request) retainedAuthorityLive() bool {
	s := r.session
	return s.retained && s.revision.authority.current.Load() == s.revision &&
		!s.runtime.host.closed.Load() && !s.runtime.lease.closed.Load() && !s.connection.closed.Load()
}

func (r Request) retainedGates() [4]*sync.RWMutex {
	s := r.session
	return [4]*sync.RWMutex{&s.runtime.host.gate, &s.runtime.lease.gate, &s.revision.authority.gate, &s.connection.gate}
}

func (r Request) lockRetainedAuthority() bool {
	if !r.retainedAuthorityLive() {
		return false
	}
	gates := r.retainedGates()
	for i, gate := range gates {
		if !gate.TryRLock() {
			for j := i - 1; j >= 0; j-- {
				gates[j].RUnlock()
			}
			return false
		}
	}
	if r.retainedAuthorityLive() {
		return true
	}
	r.unlockRetainedAuthority()
	return false
}

func (r Request) unlockRetainedAuthority() {
	gates := r.retainedGates()
	for i := len(gates) - 1; i >= 0; i-- {
		gates[i].RUnlock()
	}
}

// DispatchRetaining issues an originating attestation only on a successfully
// admitted completion of the declared creating operation. Subject identifies
// the domain object or query established by that completion.
func (d *Dispatcher[C, R]) DispatchRetaining(ctx context.Context, request Request, command C,
	admission func() error, subject func(R) StateSubject) (R, *RetainedState, error) {
	var zero R
	if subject == nil || !d.begin(ctx, request) || !d.authorizer.accepts(request) || !request.lockRetainedAuthority() {
		return zero, nil, ErrDenied
	}
	defer request.unlockRetainedAuthority()
	declaration, resources, err := d.authorizer.authorize(ctx, request, command, d.binding.operations)
	if err == nil && declaration.Creates == nil {
		err = ErrMismatch
	}
	var original []StateOperand
	if err == nil {
		original, err = snapshotStateOperands(resources)
	}
	span := d.auditing.decision(d.binding, request, declaration, resources, err, nil)
	if err != nil {
		return zero, nil, err
	}
	var state *RetainedState
	result, err := d.execute(ctx, request, command, admission, declaration, resources, span, nil, nil,
		func(binding *Binding, result R) error {
			object := subject(result)
			if !validStateSubject(object.ID) {
				return ErrMismatch
			}
			scope := StateScope{
				contract: declaration.Creates, host: request.session.runtime.host, caller: request.Caller(),
				profile: binding.profile, operation: binding.operation, resources: original,
				route: binding.policyID, backend: binding.backend, identity: binding.effective,
				representation: d.binding.representation, subject: object.ID, protocol: request.Protocol(),
				resultBytes: request.ResultBytes(), executionLimit: object.ExecutionDeadline,
				original: audit.Reference{Runtime: binding.Generation(), Request: request.Correlation()},
			}
			if declaration.Creates.owner == ConnectionOwned {
				scope.connection = request.session.connection
			}
			state = &RetainedState{scope: scope}
			return nil
		})
	return result, state, err
}

func snapshotStateOperands(resources []BoundResource) ([]StateOperand, error) {
	original := make([]StateOperand, len(resources))
	for i, operand := range resources {
		proof, ok := operand.Proof.(retainedResourceProof)
		if !ok || proof.scopeID == "" {
			return nil, ErrMismatch
		}
		resources[i].Proof = proof.native
		operand.Proof = nil
		original[i] = StateOperand{BoundResource: operand, scopeID: proof.scopeID}
	}
	return original, nil
}

// DispatchRetained admits one later action and commits its output through
// release while the current authority and domain guard are both held. Release
// commits a bounded handoff and must not commit any output on failure. A wait
// or queue boundary reacquires admission when an effect or release is ready.
func (d *Dispatcher[C, R]) DispatchRetained(ctx context.Context, request Request, command C, reference string,
	lookup func(context.Context, string) (StateLease[C], bool), release func(R) error) error {
	if !d.begin(ctx, request) || !d.authorizer.accepts(request) || !request.retainedAuthorityLive() {
		return ErrStateAccessDenied
	}
	declared := d.authorizer.declarations.byKey[d.authorizer.key(command)]
	if declared.Uses == nil || lookup == nil || release == nil {
		return ErrStateAccessDenied
	}
	if !declared.Uses.contract.validReference(reference) {
		d.auditing.decision(d.binding, request, Declaration{}, nil, ErrInvalidStateReference, nil)
		return ErrInvalidStateReference
	}
	declaration, err := d.authorizer.authorizeAction(ctx, request, command, d.binding.operations)
	if err != nil {
		d.auditing.decision(d.binding, request, declaration, nil, err, nil)
		return ErrStateAccessDenied
	}
	if !request.lockRetainedAuthority() {
		d.auditing.decision(d.binding, request, declaration, nil, errStateUnauthorized, nil)
		return ErrStateAccessDenied
	}
	defer request.unlockRetainedAuthority()
	return d.useState(ctx, request, declaration, reference, lookup, release)
}

func (d *Dispatcher[C, R]) useState(ctx context.Context, request Request, declaration Declaration, reference string,
	lookup func(context.Context, string) (StateLease[C], bool), release func(R) error) error {
	lease, found := lookup(ctx, reference)
	if lease.Unlock != nil {
		defer lease.Unlock()
	}
	deny := func(reason error) error {
		d.auditing.decision(d.binding, request, declaration, nil, reason, nil)
		return ErrStateNotFound
	}
	if !found || lease.State == nil || lease.Validate == nil || lease.Unlock == nil {
		return deny(errStateInvalid)
	}
	scope := lease.State.scope
	action := declaration.Uses
	if !scope.caller.samePrincipal(request.Caller()) {
		return deny(errStateUnauthorized)
	}
	if !scope.compatible(action, request, d.selected.ID, d.selected.Identity, d.binding.representation) {
		return deny(errStateInvalid)
	}
	if d.authorizer.key(lease.Command) != declaration.Key {
		return deny(errStateUnauthorized)
	}
	resolved, err := d.authorizer.resolveState(ctx, lease.Command, scope)
	if err != nil {
		return deny(errStateUnauthorized)
	}
	resources, err := authorizeOperands(declaration, resolved)
	if err != nil || !scope.restrictOperands(action, resources) {
		return deny(errStateUnauthorized)
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := lease.Validate(ctx, scope); err != nil {
			return errStateInvalid
		}
		return ctx.Err()
	}
	if err := check(); err != nil {
		return deny(err)
	}
	span := d.auditing.decision(d.binding, request, declaration, resources, nil, &scope.original)
	progress := new(retainedProgress)
	_, err = d.execute(ctx, request, lease.Command, nil, declaration, resources, span, check, progress,
		func(_ *Binding, result R) error { return release(result) })
	if err != nil {
		return progress.failure(err)
	}
	return nil
}

func (s StateScope) compatible(a *StateAction, request Request, backend BackendID, identity Identity, representation RepresentationID) bool {
	if s.contract != a.contract || s.host != request.session.runtime.host ||
		s.backend != backend || s.identity != identity || s.representation != representation ||
		(s.original.Runtime == request.session.runtime.generation && s.original.Request == request.Correlation()) ||
		(s.contract.owner == ConnectionOwned && s.connection != request.session.connection) {
		return false
	}
	return s.protocol == request.Protocol() ||
		(slices.Contains(a.revisions, s.protocol) && slices.Contains(a.revisions, request.Protocol()))
}

func (s StateScope) restrictOperands(action *StateAction, resources []BoundResource) bool {
	for i, operand := range resources {
		index := action.operands[i]
		if index >= len(s.resources) {
			return false
		}
		old := s.resources[index]
		proof, scoped := operand.Proof.(retainedResourceProof)
		if old.Kind != operand.Kind || old.Role != operand.Role || old.ID != operand.ID ||
			old.Relative != operand.Relative || !scoped || old.scopeID != proof.scopeID {
			return false
		}
		resources[i].Proof = proof.native
		resources[i].Limits = resource.Limits{
			File: min(old.Limits.File, operand.Limits.File), Write: min(old.Limits.Write, operand.Limits.Write),
			Scan: min(old.Limits.Scan, operand.Limits.Scan), Result: min(old.Limits.Result, operand.Limits.Result),
			Temp: min(old.Limits.Temp, operand.Limits.Temp),
		}
	}
	return true
}
