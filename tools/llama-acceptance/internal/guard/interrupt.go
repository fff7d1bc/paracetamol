package guard

import (
	"context"
	"errors"
)

// Interrupted recognizes only cancellation of the outer operator context.
// Go 1.26's signal.NotifyContext has a signal-specific cause. A joined kernel,
// memory or cleanup fault must still block the campaign.
func Interrupted(operator context.Context, err error) bool {
	if operator.Err() != context.Canceled || err == nil {
		return false
	}
	if group, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range group.Unwrap() {
			if !Interrupted(operator, e) {
				return false
			}
		}
		return true
	}
	if e := errors.Unwrap(err); e != nil {
		return Interrupted(operator, e)
	}
	return errors.Is(err, context.Canceled) || errors.Is(err, context.Cause(operator))
}
