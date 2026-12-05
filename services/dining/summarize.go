package dining

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WilliamsStudentsOnline/wso-gpu/lib/llm"
)

// retry once past this length
const retryLength = 45

const systemPrompt = `You write the one-line dining hall menu summary shown in a narrow table cell on a college website.

Rules:
- Aim for about 30 characters, at most 45.
- Name at most three dishes; two will often suffice, and use two when three would pass 45 characters. Prioritize mains over sides.
- Keep qualifiers that matter to diners exactly as written: Halal, Kosher, Vegan, Gluten-Free.
- Keep each dish's descriptive words and format as written (e.g. "Herb Roasted", "Shredded", "Scrambled", "Vegetable", "Sandwich").
- Drop only plating details (e.g. "Thighs", "Quarters", "Style"), sauces, and "w/" add-ons.
- Join dishes with commas.
- Shorten by dropping words, never by cutting a word off or abbreviating it.
- Name specific dishes (e.g. "Corn Chowder", "Lentil Soup"), never a bare category like "Soups".
- Use only dishes from the list. No extra words, no trailing period.

Examples:
Mains: Halal Caribbean Style Jerk Chicken Thighs; BBQ Pulled Pork Sandwich w/ Coleslaw; Eggplant Steak w/ Charred Vegetable Demi Glace; Spicy Coconut Tofu
Summary: Halal Jerk Chicken, BBQ Pulled Pork Sandwich

Mains: Skiers French Toast; Vegetable Frittata; Fried Tater Tots
Summary: Skiers French Toast, Vegetable Frittata

Mains: Halal Chipotle Shredded Chicken; Pork Carnitas; Loaded Veggie Scramble
Summary: Halal Chipotle Shredded Chicken, Carnitas`

var schema = json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"}},"required":["summary"]}`)

type Summarizer struct {
	LLM   *llm.Client
	Model string
}

func userPrompt(s Selection) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Meal: %s\n", s.Meal)
	if len(s.Mains) > 0 {
		fmt.Fprintf(&b, "Mains: %s\n", strings.Join(s.Mains, "; "))
	}
	if len(s.Sides) > 0 {
		fmt.Fprintf(&b, "Sides: %s\n", strings.Join(s.Sides, "; "))
	}
	b.WriteString("Summary:")
	return b.String()
}

// allowed beyond menu words
var extraWords = map[string]bool{"veggie": true}

func (z Summarizer) Summarize(ctx context.Context, s Selection) (string, error) {
	msgs := []llm.Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt(s)},
	}
	first, err := z.ask(ctx, msgs)
	if err != nil {
		return "", err
	}
	bad := unknownWords(first, s)
	n := utf8.RuneCountInString(first)
	if len(bad) == 0 && n <= retryLength {
		return first, nil
	}
	fix := fmt.Sprintf("That is %d characters. Make it shorter, about 30.", n)
	if len(bad) > 0 {
		fix = fmt.Sprintf("%q is not a word from the menu. Use whole words from the dish names.", strings.Join(bad, " "))
	}
	msgs = append(msgs, llm.Message{Role: "assistant", Content: first}, llm.Message{Role: "user", Content: fix})
	second, err := z.ask(ctx, msgs)
	switch {
	case err == nil && len(unknownWords(second, s)) == 0 && (len(bad) > 0 || utf8.RuneCountInString(second) < n):
		return second, nil
	case len(bad) == 0:
		return first, nil
	default:
		return "", fmt.Errorf("summary %q uses words not on the menu", first)
	}
}

func unknownWords(summary string, s Selection) []string {
	known := map[string]bool{}
	for _, name := range append(append([]string{}, s.Mains...), s.Sides...) {
		for _, w := range words(name) {
			known[w] = true
		}
	}
	var bad []string
	for _, w := range words(summary) {
		if !known[w] && !extraWords[w] && !startsKnown(w, known) {
			bad = append(bad, w)
		}
	}
	return bad
}

// allow clips (e.g. "Parm") but not stubs (e.g. "Med", "McM")
func startsKnown(w string, known map[string]bool) bool {
	if len(w) < 4 {
		return false
	}
	for k := range known {
		if strings.HasPrefix(k, w) {
			return true
		}
	}
	return false
}

// lowercased, plurals folded (e.g. "Burgers" -> "burger")
func words(s string) []string {
	ws := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for i, w := range ws {
		if len(w) > 3 {
			ws[i] = strings.TrimSuffix(w, "s")
		}
	}
	return ws
}

func (z Summarizer) ask(ctx context.Context, msgs []llm.Message) (string, error) {
	think := false
	resp, err := z.LLM.Chat(ctx, llm.ChatRequest{
		Model:    z.Model,
		Messages: msgs,
		Format:   schema,
		Think:    &think,
		// prompts stay under 1k tokens
		Options: map[string]any{"temperature": 0.2, "num_predict": 64, "num_ctx": 2048},
	})
	if err != nil {
		return "", err
	}
	summary := parseReply(resp.Content)
	if summary == "" {
		return "", fmt.Errorf("empty summary")
	}
	return summary, nil
}

// older Ollama ignores format and replies in plain text
func parseReply(content string) string {
	var out struct {
		Summary string `json:"summary"`
	}
	s := content
	if json.Unmarshal([]byte(content), &out) == nil {
		s = out.Summary
	} else if line, _, _ := strings.Cut(strings.TrimSpace(content), "\n"); line != "" {
		s = strings.TrimPrefix(line, "Summary:")
	}
	s = strings.Trim(strings.TrimSpace(s), "\"'`")
	return strings.TrimSpace(strings.TrimSuffix(s, "."))
}
