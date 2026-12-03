package strictjson

import "context"

type limitsKey struct{}

// WithLimits carries byte and structure limits from an admitted ingress.
func WithLimits(ctx context.Context, limits Limits) context.Context {
	return context.WithValue(ctx, limitsKey{}, limits)
}

// LimitsFor returns the ingress limits or the defaults for direct callers.
func LimitsFor(ctx context.Context) Limits {
	if ctx != nil {
		if limits, ok := ctx.Value(limitsKey{}).(Limits); ok {
			return limits
		}
	}
	return Limits{}
}
