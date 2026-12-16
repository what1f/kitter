package i18n

import (
	"fmt"
	"strconv"
	"strings"
)

type yamlFrame struct {
	indent int
	key    string
}

// parseFlatYAML parses a nested key-value YAML mapping into dot-separated flat keys.
func parseFlatYAML(data []byte) (map[string]string, error) {
	text := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
	lines := strings.Split(text, "\n")

	out := make(map[string]string, len(lines))
	var stack []yamlFrame

	for idx, rawLine := range lines {
		lineNo := idx + 1
		line := strings.TrimSuffix(rawLine, "\r")

		indent := 0
		for indent < len(line) && line[indent] == ' ' {
			indent++
		}
		if indent < len(line) && line[indent] == '\t' {
			return nil, fmt.Errorf("line %d: tabs are not allowed for YAML indentation", lineNo)
		}
		trimmed := line[indent:]
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			continue
		}

		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}

		colonIdx := findMappingColon(trimmed)
		if colonIdx < 0 {
			return nil, fmt.Errorf("line %d: expected key: value mapping", lineNo)
		}

		rawKey := strings.TrimSpace(trimmed[:colonIdx])
		key, err := parseScalar(rawKey)
		if err != nil {
			return nil, fmt.Errorf("line %d: invalid key: %w", lineNo, err)
		}
		if key == "" {
			return nil, fmt.Errorf("line %d: empty key", lineNo)
		}

		rawVal := strings.TrimSpace(trimmed[colonIdx+1:])
		if rawVal == "" || strings.HasPrefix(rawVal, "#") {
			stack = append(stack, yamlFrame{indent: indent, key: key})
			continue
		}

		val, err := parseScalar(rawVal)
		if err != nil {
			return nil, fmt.Errorf("line %d: invalid value for %q: %w", lineNo, key, err)
		}

		fullKey := joinFrames(stack, key)
		out[fullKey] = val
	}

	return out, nil
}

func joinFrames(stack []yamlFrame, leaf string) string {
	if len(stack) == 0 {
		return leaf
	}
	var b strings.Builder
	for _, frame := range stack {
		b.WriteString(frame.key)
		b.WriteByte('.')
	}
	b.WriteString(leaf)
	return b.String()
}

func findMappingColon(s string) int {
	inSingle := false
	inDouble := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
			} else if c == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		switch c {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case ':':
			if i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t' {
				return i
			}
		}
	}
	return -1
}

func parseScalar(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	switch s[0] {
	case '"':
		return parseDoubleQuoted(s)
	case '\'':
		return parseSingleQuoted(s)
	default:
		// Strip trailing inline comment preceded by whitespace.
		for i := 1; i < len(s); i++ {
			if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
				s = s[:i]
				break
			}
		}
		return strings.TrimSpace(s), nil
	}
}

func parseSingleQuoted(s string) (string, error) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		if s[i] == '\'' {
			if i+1 < len(s) && s[i+1] == '\'' {
				b.WriteByte('\'')
				i++
				continue
			}
			rest := strings.TrimSpace(s[i+1:])
			if rest != "" && !strings.HasPrefix(rest, "#") {
				return "", fmt.Errorf("unexpected trailing characters after closing quote")
			}
			return b.String(), nil
		}
		b.WriteByte(s[i])
	}
	return "", fmt.Errorf("unterminated single-quoted string")
}

func parseDoubleQuoted(s string) (string, error) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			rest := strings.TrimSpace(s[i+1:])
			if rest != "" && !strings.HasPrefix(rest, "#") {
				return "", fmt.Errorf("unexpected trailing characters after closing quote")
			}
			return b.String(), nil
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			return "", fmt.Errorf("unterminated escape sequence")
		}
		switch s[i] {
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case '/':
			b.WriteByte('/')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '0':
			b.WriteByte(0)
		case 'a':
			b.WriteByte('\a')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case 'e':
			b.WriteByte(0x1b)
		case 'x':
			r, err := parseHexRune(s, i+1, 2)
			if err != nil {
				return "", err
			}
			b.WriteRune(r)
			i += 2
		case 'u':
			r, err := parseHexRune(s, i+1, 4)
			if err != nil {
				return "", err
			}
			b.WriteRune(r)
			i += 4
		case 'U':
			r, err := parseHexRune(s, i+1, 8)
			if err != nil {
				return "", err
			}
			b.WriteRune(r)
			i += 8
		default:
			b.WriteByte(s[i])
		}
	}
	return "", fmt.Errorf("unterminated double-quoted string")
}

func parseHexRune(s string, start, width int) (rune, error) {
	if start+width > len(s) {
		return 0, fmt.Errorf("truncated hex escape")
	}
	v, err := strconv.ParseUint(s[start:start+width], 16, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid hex escape: %w", err)
	}
	return rune(v), nil
}
