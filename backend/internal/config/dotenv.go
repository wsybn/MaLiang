package config

import (
	"errors"
	"log"
	"os"
	"regexp"
	"strings"
)

// Python's Unicode whitespace, excluding physical line breaks (CR and LF).
const dotEnvLineSpace = `[\t\v\f\x1c-\x1f\x{85}\p{Z}]`

var (
	dotEnvKey        = regexp.MustCompile(`^(?:export[ \t]+)?(?:'([^'\n]+)'|([^=#\s']+))[ \t]*`)
	singleQuoted     = regexp.MustCompile(`^'((?:\\'|[^'])*)'`)
	doubleQuoted     = regexp.MustCompile(`^"((?:\\"|[^"])*)"`)
	dotEnvAssignment = regexp.MustCompile(`^=` + dotEnvLineSpace + `*`)
	unquotedComment  = regexp.MustCompile(dotEnvLineSpace + `+#.*$`)
	dotEnvRef        = regexp.MustCompile(`\$\{([^}:]*)(?::-([^}]*))?\}`)
	singleEscapes    = strings.NewReplacer(`\\`, `\`, `\'`, `'`)
	doubleEscapes    = strings.NewReplacer(`\\`, `\`, `\'`, `'`, `\"`, `"`,
		`\a`, "\a", `\b`, "\b", `\f`, "\f", `\n`, "\n", `\r`, "\r", `\t`, "\t", `\v`, "\v")
)

// A nil binding represents a declared key without an assignment.
type dotEnvBindings map[string]*string

func (b dotEnvBindings) resolve(ref string) string {
	name, fallback, _ := strings.Cut(ref[2:len(ref)-1], ":-")
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	value, ok := b[name]
	if !ok {
		return fallback
	}
	if value == nil {
		return ""
	}
	return *value
}

// readDotEnv resolves bindings in file order, like load_dotenv(override=False).
func readDotEnv(path string) (dotEnvBindings, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	input := strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\r", "\n")
	values := make(dotEnvBindings)
	for line := 1; input != ""; {
		name, value, rest, err := dotEnvBinding(input)
		tail, next, _ := strings.Cut(rest, "\n")
		if tail = strings.TrimSpace(tail); err == nil && tail != "" && !strings.HasPrefix(tail, "#") {
			err = errors.New("unexpected text after dotenv binding")
		}
		if err != nil {
			log.Printf("%s:%d: %v", path, line, err)
		} else if name != "" {
			if value != nil {
				*value = dotEnvRef.ReplaceAllStringFunc(*value, values.resolve)
			}
			values[name] = value
		}
		line += strings.Count(input[:len(input)-len(next)], "\n")
		input = next
	}
	return values, nil
}

// rest starts at the unconsumed tail, including when parsing fails.
func dotEnvBinding(input string) (name string, value *string, rest string, err error) {
	input = strings.TrimLeft(input, " \t")
	if input == "" || input[0] == '\n' || input[0] == '#' {
		return "", nil, input, nil
	}
	key := dotEnvKey.FindStringSubmatch(input)
	if key == nil {
		return "", nil, input, errors.New("invalid dotenv key")
	}
	name = key[1] + key[2]
	input = input[len(key[0]):]
	assignment := dotEnvAssignment.FindString(input)
	if assignment == "" {
		return name, nil, input, nil
	}
	raw, rest, err := dotEnvValue(input[len(assignment):])
	return name, &raw, rest, err
}

func dotEnvValue(input string) (value, rest string, err error) {
	for _, style := range []struct {
		quote   byte
		pattern *regexp.Regexp
		escapes *strings.Replacer
	}{{'\'', singleQuoted, singleEscapes}, {'"', doubleQuoted, doubleEscapes}} {
		if input != "" && input[0] == style.quote {
			match := style.pattern.FindStringSubmatch(input)
			if match == nil {
				return "", input, errors.New("unterminated quoted dotenv value")
			}
			return style.escapes.Replace(match[1]), input[len(match[0]):], nil
		}
	}
	raw, _, _ := strings.Cut(input, "\n")
	return strings.TrimSpace(unquotedComment.ReplaceAllString(raw, "")), input[len(raw):], nil
}
