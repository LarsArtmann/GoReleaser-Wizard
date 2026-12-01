package domain

// oneOf reports whether value is one of the allowed enum members.
// It replaces the per-enum "switch { case ...: return true; default: return false }"
// membership switches so each enum states its valid set exactly once.
func oneOf[T comparable](value T, allowed ...T) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}

	return false
}
