package presentation

func depthQualification(depth int) string {
	if depth == 0 {
		return " (not requested; not a no-calls observation)"
	}
	return " (requested scope)"
}
