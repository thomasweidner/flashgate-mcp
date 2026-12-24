package execution

// Strategy belongs to a typed operation declaration. The zero value keeps
// existing operations synchronous.
type Strategy uint8

const (
	SyncOnly Strategy = iota
	AsyncOptional
	AsyncRequired
)

type executionMode uint8

const (
	executeSynchronously executionMode = iota
	executeAsynchronously
)

// selectExecution is evaluated before dispatch. The caller supplies verified
// availability, including route admission and any required client capability.
// It must never be called as a retry after an operation has been started.
func (s Strategy) selectExecution(syncSafe, tasksAvailable, preferAsync bool) (executionMode, error) {
	switch s {
	case SyncOnly:
		if syncSafe {
			return executeSynchronously, nil
		}
	case AsyncOptional:
		if tasksAvailable && (preferAsync || !syncSafe) {
			return executeAsynchronously, nil
		}
		if syncSafe {
			return executeSynchronously, nil
		}
	case AsyncRequired:
		if tasksAvailable {
			return executeAsynchronously, nil
		}
	default:
		return 0, ErrMismatch
	}
	return 0, ErrUnsupported
}
