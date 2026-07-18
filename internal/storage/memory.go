package storage

// PlainProtector is intentionally exported only for tests and non-persistent
// development stores. Production startup always uses DPAPIProtector.
type PlainProtector struct{}

func (PlainProtector) Protect(value []byte) ([]byte, error) {
	return append([]byte(nil), value...), nil
}
func (PlainProtector) Unprotect(value []byte) ([]byte, error) {
	return append([]byte(nil), value...), nil
}
