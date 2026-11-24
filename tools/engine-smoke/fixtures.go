package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// The screen uses fixed literals and greedy decoding so repeat runs are
// comparable. These values are tracked fixtures, not model output.
const (
	literalValue   = "PARACETAMOL_SMOKE_42"
	streamValue    = "PARACETAMOL_STREAM_7"
	toolValue      = "READ_OK"
	toolFunction   = "read"
	toolResult     = "smoke-host"
	oracleSentinel = "SMOKE_ORACLE_OK"
)

// retrievalRecords stays near four thousand tokens so the case forces retrieval
// across a long prompt instead of recency or paraphrase. Numeric tables
// tokenize at roughly 2.5 characters per token, so 150 records is about 4K.
const retrievalRecords = 150

var retrievalKeys = []int{0, 30, 60, 75, 120, 149}

func retrievalValue(index int) string {
	return fmt.Sprintf("VALUE_%09d", 100000003+index*7919)
}

func retrievalFixture() (prompt, want string) {
	var builder strings.Builder
	builder.WriteString("Synthetic immutable records follow. Retrieve only the requested keys in the requested order. Do not infer values from keys.\n")
	for index := 0; index < retrievalRecords; index++ {
		fmt.Fprintf(&builder, "record-%06d = %s; checksum-label synthetic-only.\n", index, retrievalValue(index))
	}
	names := make([]string, len(retrievalKeys))
	values := make([]string, len(retrievalKeys))
	for offset, key := range retrievalKeys {
		names[offset] = fmt.Sprintf("record-%06d", key)
		values[offset] = retrievalValue(key)
	}
	fmt.Fprintf(&builder, "Return exactly the values for %s, joined by a single comma, without spaces or explanation.", strings.Join(names, ", "))
	return builder.String(), strings.Join(values, ",")
}

func literalPrompt() string {
	return fmt.Sprintf("Reply with exactly this text and nothing else, without code fences or commentary: <license>%s</license>", literalValue)
}

func literalWant() string {
	return fmt.Sprintf("<license>%s</license>", literalValue)
}

func toolDefinition() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        toolFunction,
			"description": "Read one absolute file path and return its contents.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Absolute file path"},
				},
				"required": []string{"path"},
			},
		},
	}
}

func codingPrompt() string {
	return `Write original Go standard-library-only code in package main implementing:

func RotateRight(values []int64, n int) []int64

Return a new slice holding the values rotated right by n positions: the last n
elements move to the front. n may be zero, negative, or larger than the input in
either direction, so normalize it modulo len(values) with the mathematically
correct sign (a negative n rotates left). Never mutate values. The result must
not alias values, and an empty input returns an empty or nil slice. Do not add a
main function, tests, I/O, networking, or third-party packages.

Return exactly one JSON object with a single string field named code containing
the complete source file. No markdown fences.`
}

// codingHarness is appended next to the generated file inside the CPU sandbox.
// It checks values, input immutability, and aliasing, then prints one sentinel.
const codingHarness = `package main

import (
	"fmt"
	"os"
)

type rotateCase struct {
	values []int64
	n      int
	want   []int64
}

var rotateCases = []rotateCase{
	{nil, 0, nil},
	{[]int64{7}, 5, []int64{7}},
	{[]int64{1, 2, 3}, 1, []int64{3, 1, 2}},
	{[]int64{1, 2, 3}, -1, []int64{2, 3, 1}},
	{[]int64{1, 2, 3, 4}, 6, []int64{3, 4, 1, 2}},
	{[]int64{1, 2, 3, 4}, -6, []int64{3, 4, 1, 2}},
	{[]int64{1, 2, 3, 4, 5}, 0, []int64{1, 2, 3, 4, 5}},
}

func sameInts(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

func failure(index int, what string, got, want []int64) {
	fmt.Printf("case %d %s: got %v want %v\n", index, what, got, want)
	os.Exit(1)
}

func main() {
	for index, test := range rotateCases {
		input := append([]int64{}, test.values...)
		got := RotateRight(input, test.n)
		if !sameInts(input, test.values) {
			failure(index, "mutated the input", input, test.values)
		}
		if !sameInts(got, test.want) {
			failure(index, "returned the wrong values", got, test.want)
		}
		if len(got) > 0 {
			got[0] = ^got[0]
			if !sameInts(input, test.values) {
				failure(index, "returned storage that aliases the input", got, test.want)
			}
		}
	}
	fmt.Println("` + oracleSentinel + `")
}
`

const codingModule = "module smoke\n\ngo 1.26\n"

// extractSolution accepts exactly one JSON object with a single string code
// field, mirroring the tracked acceptance contract. Markdown or prose fails
// rather than being repaired.
func extractSolution(content string) (string, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return "", fmt.Errorf("model returned empty content")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &object); err != nil {
		return "", fmt.Errorf("model did not return one JSON object: %w", err)
	}
	if len(object) != 1 {
		return "", fmt.Errorf("model returned %d JSON fields, want exactly code", len(object))
	}
	raw, ok := object["code"]
	if !ok {
		return "", fmt.Errorf("model JSON has no code field")
	}
	var code string
	if err := json.Unmarshal(raw, &code); err != nil {
		return "", fmt.Errorf("model code field is not a string: %w", err)
	}
	if strings.TrimSpace(code) == "" {
		return "", fmt.Errorf("model returned empty code")
	}
	if !strings.Contains(code, "func RotateRight(") {
		return "", fmt.Errorf("model code does not define RotateRight")
	}
	return code, nil
}
