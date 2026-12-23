package utils

// Must returns value if err is nil and panics otherwise.
func Must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}
