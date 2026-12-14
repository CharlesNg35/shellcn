package engine

// InternalErrorText is what the user sees when a turn ends on a panic.
const InternalErrorText = "The assistant hit an internal error. Try again."

// InternalErrorEvent ends a turn that panicked.
func InternalErrorEvent() StreamEvent {
	return StreamEvent{Type: EventError, Err: InternalErrorText}
}
