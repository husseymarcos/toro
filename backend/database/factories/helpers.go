package factories

// ptrTo returns a pointer to v, for filling nullable model fields in
// factory definitions.
func ptrTo[T any](v T) *T {
	return &v
}
