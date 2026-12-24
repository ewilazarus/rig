package config

// Match reports whether branch matches pattern. It supports *, ? and [...],
// and unlike path.Match lets them match a slash. An unclosed [ is literal.
func Match(pattern, branch string) bool {
	p, s := []rune(pattern), []rune(branch)
	pi, si := 0, 0
	star, retry := -1, 0
	for si < len(s) {
		if pi < len(p) && p[pi] == '*' {
			star, retry = pi, si
			pi++
			continue
		}
		if pi < len(p) {
			if ok, width := matchOne(p[pi:], s[si]); ok {
				pi += width
				si++
				continue
			}
		}
		if star < 0 {
			return false
		}
		// Let the last star swallow one more character and try again.
		retry++
		pi, si = star+1, retry
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

// matchOne matches r against the first element of p, which is width runes long.
func matchOne(p []rune, r rune) (ok bool, width int) {
	switch p[0] {
	case '?':
		return true, 1
	case '[':
		return matchClass(p, r)
	}
	return p[0] == r, 1
}

func matchClass(p []rune, r rune) (ok bool, width int) {
	start := 1
	negate := start < len(p) && p[start] == '!'
	if negate {
		start++
	}
	end := start + 1 // a ] right after the opening is an ordinary member
	for end < len(p) && p[end] != ']' {
		end++
	}
	if end >= len(p) {
		return r == '[', 1
	}
	found := false
	for i := start; i < end; i++ {
		if i+2 < end && p[i+1] == '-' {
			found = found || p[i] <= r && r <= p[i+2]
			i += 2
			continue
		}
		found = found || p[i] == r
	}
	return found != negate, end + 1
}
