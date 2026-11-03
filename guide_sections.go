package promptrepo

import (
	"bufio"
	"regexp"
	"strings"
)

var guideMarker = regexp.MustCompile(`^<!-- guide:begin (overview|inputs|example|checks|recovery) ([A-Za-z0-9_.-]+) -->$`)
var guideFence = regexp.MustCompile("^(`{3,}|~{3,})")

// SelectGuideSection recognizes only author-generated markers, never headings or code.
func SelectGuideSection(body, role, section string) (string, []string, error) {
	if section == "" {
		section = "full"
	}
	valid := map[string]bool{"full": true, "overview": true, "inputs": true, "example": true, "checks": true, "recovery": true}
	if !valid[section] {
		return "", nil, NewError("GUIDE_SECTION_INVALID", "Unknown guide section.", false, nil)
	}
	invalid := func(message string) (string, []string, error) {
		if section == "full" {
			return body, []string{"full"}, nil
		}
		return "", nil, NewError("GUIDE_SECTIONS_INVALID", message, false, nil)
	}
	parts := map[string]string{}
	key := ""
	var part strings.Builder
	fence := ""
	scanner := bufio.NewScanner(strings.NewReader(body))
	scanner.Buffer(make([]byte, 4096), MaxGuideBytes)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		mark := guideFence.FindString(trimmed)
		if fence != "" {
			if len(mark) >= len(fence) && mark[0] == fence[0] && strings.TrimSpace(strings.TrimPrefix(trimmed, mark)) == "" {
				fence = ""
			}
			if key != "" {
				part.WriteString(line + "\n")
			}
			continue
		}
		if mark != "" {
			fence = mark
			if key != "" {
				part.WriteString(line + "\n")
			}
			continue
		}
		if match := guideMarker.FindStringSubmatch(line); match != nil {
			next := match[2] + ":" + match[1]
			if key != "" {
				return invalid("Nested guide markers.")
			}
			if _, exists := parts[next]; exists {
				return invalid("Duplicate guide section.")
			}
			key = next
			part.Reset()
			continue
		}
		if line == "<!-- guide:end -->" {
			if key == "" {
				return invalid("Unmatched guide marker.")
			}
			parts[key] = part.String()
			key = ""
			continue
		}
		if strings.HasPrefix(line, "<!-- guide:begin ") {
			return invalid("Invalid guide marker.")
		}
		if key != "" {
			part.WriteString(line + "\n")
		}
	}
	if scanner.Err() != nil || key != "" {
		return invalid("Incomplete guide section.")
	}
	available := []string{"full"}
	for _, name := range []string{"overview", "inputs", "example", "checks", "recovery"} {
		_, local := parts[role+":"+name]
		_, global := parts["global:"+name]
		if local || global {
			available = append(available, name)
		}
	}
	if section == "full" {
		return body, available, nil
	}
	if text, ok := parts[role+":"+section]; ok {
		return text, available, nil
	}
	if text, ok := parts["global:"+section]; ok {
		return text, available, nil
	}
	return "", available, NewError("GUIDE_SECTION_UNAVAILABLE", "This guide does not provide the requested role section.", false, nil)
}
