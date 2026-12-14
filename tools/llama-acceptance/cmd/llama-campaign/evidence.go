package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"paracetamol/internal/benchmark"
	"paracetamol/tools/internal/smokereport"
	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/report"
	"paracetamol/tools/llama-acceptance/internal/scenarios"
)

func readRecord(path string, v any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return fmt.Errorf("require bounded regular record %s", path)
	}
	return benchmark.ReadJSON(path, v, true)
}

func (p plan) validatePreflight(t task, pre report.Preflight, instance, container, anchor string) error {
	a, b, m := p.Prepared[t.Arm], p.Spec.arm(t.Arm), presets[t.Preset]
	if pre.Schema != report.PreflightSchema || pre.Model != m.Model || pre.Route != m.Route || pre.Instance != instance || pre.Inventory != a.Inventory[t.Preset] ||
		pre.ContainerID != container || rawID(pre.ImageID) != rawID(b.ImageID) || pre.Source != a.Source || pre.SourceTree != a.Tree || pre.Patches != a.Patches || pre.ROCm != a.ROCm ||
		pre.RenderNode != p.Spec.RenderNode || pre.ToolSHA256 != p.Tools[checker] || !hexID(pre.MatchSHA256, 64) {
		return fmt.Errorf("live preflight differs from the frozen build, gateway or policy")
	}
	if anchor != "" && pre.MatchSHA256 != anchor {
		return fmt.Errorf("live sampling, fixtures, model, inventory, host or runtime differs from the matched arm")
	}
	return nil
}

// Public case names alone do not identify defects. Only allow a carry when
// both fresh arms saw the same exact request, answer/stop symptom and work.
// Never hash an entire response including volatile IDs and timing fields.
func signature(name, requestSHA string, raw []byte, ceiling bool) miss {
	m := miss{Case: name}
	var response struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   *string           `json:"content"`
				Reasoning string            `json:"reasoning_content"`
				Tools     []json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Input   int `json:"prompt_tokens"`
			Output  int `json:"completion_tokens"`
			Details struct {
				Cached *int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if !hexID(requestSHA, 64) || json.Unmarshal(raw, &response) != nil || len(response.Choices) != 1 {
		return m
	}
	choice, work := response.Choices[0], response.Usage
	if choice.Message.Content == nil || len(choice.Message.Tools) != 0 || work.Input <= 0 || work.Output <= 0 || work.Details.Cached == nil || *work.Details.Cached < 0 || *work.Details.Cached > work.Input {
		return m
	}
	content := *choice.Message.Content
	reasoning := choice.Message.Reasoning != ""
	switch {
	case ceiling && choice.Finish == "length" && content == "" && work.Output == 2048 && reasoning:
		m.Symptom = "empty-code-at-limit"
	case !ceiling && choice.Finish == "stop":
		m.Symptom = "answer-sha256:" + sha([]byte(content))
	default:
		return m
	}
	m.Conditions = sha([]byte(fmt.Sprintf("%s/%d/%d/%d/%t", requestSHA, work.Input, *work.Details.Cached, work.Output, reasoning)))
	return m
}

func codingMiss(path, id string) (miss, error) {
	const name = "coding-short"
	f, err := os.Open(path)
	if err != nil {
		return miss{}, err
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 32<<20))
	for {
		var item struct {
			Case, Path, Response string
			ID                   string `json:"request_id"`
			Request              json.RawMessage
		}
		if err := dec.Decode(&item); err != nil {
			return miss{}, fmt.Errorf("read coding request: %w", err)
		}
		if item.Case == name && item.Path == "/v1/chat/completions" && item.ID == id && len(item.Request) > 0 && item.Request[0] == '{' {
			return signature(name, sha(item.Request), []byte(item.Response), true), nil
		}
	}
}

func readSmoke(dir, url string, pre report.Preflight, code int) (outcome, error) {
	var r smokereport.Report
	result := outcome{Preflight: &pre}
	if err := readRecord(filepath.Join(dir, "result.json"), &r); err != nil {
		return result, err
	}
	if r.Schema != smokereport.Schema || r.Tool != r.Schema || r.Gateway != url || r.Model != pre.Model || r.Route != pre.Route || r.Effort != "xhigh" || r.Instance != pre.Instance || r.Inventory != pre.Inventory {
		return result, fmt.Errorf("smoke result has mismatched checker, model or gateway identity")
	}
	if r.Status == "pass" && code == 0 && r.Speculation.Status == "verified" {
		result.Status = contract.Pass
	} else if r.Status == "fail" && code == 1 {
		result.Status = contract.Fail
	} else {
		return result, fmt.Errorf("inconsistent smoke outcome (exit %d)", code)
	}
	expected := []string{"warmup", "identity", "prefill-marker", "retrieval-4k", "literal-xml", "tool-once", "stream", "coding-short", "speculation"}
	seen := map[string]bool{}
	for i, c := range r.Cases {
		if i >= len(expected) || c.Name != expected[i] {
			return result, fmt.Errorf("unexpected smoke case order")
		}
		for _, id := range c.RequestIDs {
			if seen[id] || id == "" {
				return result, fmt.Errorf("invalid or duplicate smoke request identity")
			}
			seen[id] = true
		}
		want := 1
		switch c.Name {
		case "tool-once":
			if c.Status == "pass" || len(c.RequestIDs) > 1 {
				want = 2
			}
		case "identity", "speculation":
			want = 0
		}
		if len(c.RequestIDs) != want {
			return result, fmt.Errorf("smoke %s lacks the required request evidence", c.Name)
		}
		if c.Failure == "" && (c.Status == "pass" && i < len(expected)-1 || c.Name == "speculation" && c.Status == "verified") {
			continue
		}
		if result.Status != contract.Fail || c.Status != "fail" || c.Failure != "answer" || want == 0 ||
			i+2 != len(r.Cases) || r.Cases[i+1].Name != "speculation" || r.Cases[i+1].Status != "skipped" || r.Speculation.Status != "skipped" {
			return result, fmt.Errorf("smoke %s lacks a confirmed answer outcome: %s", c.Name, c.Detail)
		}
		m := miss{Case: c.Name}
		if c.Name == "coding-short" && len(c.RequestIDs) == 1 {
			var err error
			m, err = codingMiss(filepath.Join(dir, "requests.jsonl"), c.RequestIDs[0])
			if err != nil {
				return result, err
			}
		}
		result.Misses = []miss{m}
		return result, nil
	}
	if len(r.Cases) != len(expected) || result.Status != contract.Pass {
		return result, fmt.Errorf("incomplete smoke evidence")
	}
	return result, nil
}

func (s spec) parameters(suite string) (grader string, prefill, perf float64) {
	prefill, perf = -1, -1
	switch suite {
	case "coding":
		grader = s.CodingGrader
	case "prefill":
		prefill = *s.PrefillPercent
	case "perf":
		perf = 5
	}
	return
}

func (p plan) readCheck(dir string, t task, pre report.Preflight, code int) (outcome, error) {
	result := outcome{Preflight: &pre}
	r, err := report.LoadSummary(dir, true)
	if err != nil {
		return result, err
	}
	expected := t.Suite
	if expected == "enumerate" {
		expected = "short"
	}
	grader, prefill, perf := p.Spec.parameters(t.Suite)
	live, err := report.PreflightFor(r)
	if err != nil || live != pre || r.Backend.GatewayInstance != pre.Instance || r.Backend.BootSession != p.Boot || r.Backend.Template != p.Prepared[t.Arm].Templates[t.Preset] ||
		r.Control != "" || r.Backend.Trace != "" || r.Backend.Control != "" || r.Suite != expected || r.Diagnostic != (group{Suite: t.Suite}).diagnostic() ||
		r.GraderImage != grader || r.PrefillTolerance != prefill || r.PerfTolerance != perf {
		return result, fmt.Errorf("checker evidence differs from the preflight or scheduled suite")
	}
	result.Status = r.Status
	// A fail-fast exit is a verdict. A joined guard or publication error
	// still blocks the campaign, even if a model miss preceded it.
	if r.Status == contract.Blocked || !r.Complete && r.Status != contract.Fail ||
		r.Error != "" && r.Error != report.IncompleteDetail ||
		(r.Status == contract.Pass && code != 0) || (r.Status != contract.Pass && code != 2) {
		return result, fmt.Errorf("incomplete or inconsistent %s result (exit %d) %s", t.Suite, code, r.Error)
	}
	for _, c := range r.Cases {
		if c.Status == contract.Blocked {
			return result, fmt.Errorf("blocked %s: %s", c.Name, c.Detail)
		}
		if c.Status == contract.Pass {
			continue
		}
		m := miss{Case: c.Name}
		if c.Status == contract.Fail && c.Detail == scenarios.ExactAnswerMiss && len(c.RequestIDs) == 1 &&
			!strings.ContainsAny(c.Name, "/\\") && r.Evidence[c.Name+".response.json"] != "" {
			raw, err := os.ReadFile(filepath.Join(dir, c.Name+".response.json"))
			if err != nil {
				return result, err
			}
			m = signature(c.Name, r.Evidence[c.Name+".request.json"], raw, false)
		}
		result.Misses = append(result.Misses, m)
	}
	return result, nil
}
