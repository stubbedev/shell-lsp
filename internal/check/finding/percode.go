package finding

// PerCode computes a result the first time a code asks for it and remembers it.
func PerCode[T any](compute func(Code) (T, bool)) func(Code) (T, bool) {
	type result struct {
		value T
		ok    bool
	}
	known := map[Code]result{}
	return func(code Code) (T, bool) {
		r, asked := known[code]
		if !asked {
			r.value, r.ok = compute(code)
			known[code] = r
		}
		return r.value, r.ok
	}
}
