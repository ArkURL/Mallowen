package domain

import "strings"

// SplitTags parses a comma-separated tag list, trimming spaces and a leading
// hash, dropping empties and duplicates. At most MaxTags tags are kept.
func SplitTags(s string) []string {
	const maxTags = 4
	seen := make(map[string]bool)
	out := make([]string, 0, 4)
	for _, part := range strings.Split(s, ",") {
		tag := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "#"))
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
		if len(out) == maxTags {
			break
		}
	}
	return out
}

// JoinTags formats tags for storage.
func JoinTags(tags []string) string {
	return strings.Join(tags, ",")
}
