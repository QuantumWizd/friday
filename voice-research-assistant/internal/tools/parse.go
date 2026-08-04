package tools

// parseDraftOutput extracts title and content from the LLM output
func parseDraftOutput(output string) (title, content string) {
	// Simple parsing logic - look for TITLE: and CONTENT: markers
	lines := []rune(output)
	titleMarker := "TITLE:"
	contentMarker := "CONTENT:"

	titleStart := -1
	contentStart := -1

	// Find markers - use the longer marker length for the loop bound
	maxMarkerLen := len(titleMarker)
	if len(contentMarker) > maxMarkerLen {
		maxMarkerLen = len(contentMarker)
	}

	// Find markers
	for i := 0; i <= len(output)-maxMarkerLen; i++ {
		if i+len(titleMarker) <= len(output) && output[i:i+len(titleMarker)] == titleMarker {
			titleStart = i + len(titleMarker)
		}
		if i+len(contentMarker) <= len(output) && output[i:i+len(contentMarker)] == contentMarker {
			contentStart = i + len(contentMarker)
		}
	}

	if titleStart != -1 && contentStart != -1 {
		title = output[titleStart : contentStart-len(contentMarker)]
		content = output[contentStart:]
	} else {
		// Fallback: use first line as title, rest as content
		for i, r := range lines {
			if r == '\n' {
				title = string(lines[:i])
				if i+1 < len(lines) {
					content = string(lines[i+1:])
				}
				break
			}
		}
		if title == "" {
			title = "Research Note"
			content = output
		}
	}

	// Trim whitespace
	title = trimWhitespace(title)
	content = trimWhitespace(content)

	return title, content
}

func trimWhitespace(s string) string {
	start := 0
	end := len(s)

	for start < end && (s[start] == ' ' || s[start] == '\n' || s[start] == '\r' || s[start] == '\t') {
		start++
	}

	for end > start && (s[end-1] == ' ' || s[end-1] == '\n' || s[end-1] == '\r' || s[end-1] == '\t') {
		end--
	}

	return s[start:end]
}
