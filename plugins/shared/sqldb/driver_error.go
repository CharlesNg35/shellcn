package sqldb

// driverError reports a database failure under a plugin sentinel. Only the
// driver's own error stays reachable through errors.As (for error positions);
// the rest of the chain is text, so a timed-out or cancelled context does not
// turn a readable 503 into a bare 504 or 499.
type driverError struct {
	sentinel error
	driver   error
	msg      string
}

func (e *driverError) Error() string { return e.sentinel.Error() + ": " + e.msg }

func (e *driverError) Unwrap() []error {
	if e.driver == nil {
		return []error{e.sentinel}
	}
	return []error{e.sentinel, e.driver}
}

// DriverError wraps err under sentinel, exposing driver (the database's own
// error value found in err, or nil) and nothing else of err's chain.
func DriverError(sentinel, err, driver error) error {
	return &driverError{sentinel: sentinel, driver: driver, msg: err.Error()}
}
