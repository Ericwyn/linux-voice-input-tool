package corrector

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Replacements is an immutable snapshot shared by a recording and its config.
// Unlike the legacy file dictionary, each row is written in input,output order.
type Replacements struct {
	text      string
	matcher   *strings.Replacer
	protected []string
}

func ParseReplacements(text string) (Replacements, error) {
	var rules []rule
	var normalized []string
	var protected []string
	seen := make(map[string]string)
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(strings.ReplaceAll(line, "，", ","), ",")
		if len(fields) != 2 {
			return Replacements{}, fmt.Errorf("强制替换第 %d 行：请按「原词,纠错词」填写", i+1)
		}
		from, to := strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1])
		if from == "" || to == "" || strings.ContainsRune(line, 0) {
			return Replacements{}, fmt.Errorf("强制替换第 %d 行：原词和纠错词不能为空或含空字符", i+1)
		}
		if prev, ok := seen[from]; ok {
			if prev != to {
				return Replacements{}, fmt.Errorf("强制替换第 %d 行：同一原词指定了不同纠错词", i+1)
			}
			continue
		}
		seen[from] = to
		normalized = append(normalized, from+","+to)
		rules = append(rules, rule{variant: from, correct: to})
		// Preserve literals like C++ and C# through sentence-end trimming.
		last, _ := utf8.DecodeLastRuneInString(from)
		if !unicode.IsLetter(last) && !unicode.IsNumber(last) {
			protected = append(protected, from)
		}
	}
	if len(rules) == 0 {
		return Replacements{}, nil
	}
	// NewReplacer gives the first matching pair priority and never scans
	// inserted text again. Sort a separate copy, not the user's display order.
	sort.SliceStable(rules, func(i, j int) bool { return len(rules[i].variant) > len(rules[j].variant) })
	pairs := make([]string, 0, len(rules)*2)
	for _, r := range rules {
		pairs = append(pairs, r.variant, r.correct)
	}
	return Replacements{text: strings.Join(normalized, "\n"), matcher: strings.NewReplacer(pairs...), protected: protected}, nil
}

func (r Replacements) Apply(text string) string {
	if r.matcher == nil {
		return text
	}
	return r.matcher.Replace(text)
}

// ProtectedSources returns the source words ending in punctuation, read-only.
func (r Replacements) ProtectedSources() []string { return r.protected }
func (r Replacements) String() string             { return r.text }
func (r Replacements) IsZero() bool               { return r.text == "" }

// Keep YAML human-editable, using exactly the same format as the text area.
func (r Replacements) MarshalText() ([]byte, error) { return []byte(r.text), nil }
func (r *Replacements) UnmarshalText(b []byte) error {
	parsed, err := ParseReplacements(string(b))
	if err == nil {
		*r = parsed
	}
	return err
}
