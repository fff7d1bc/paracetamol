package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"paracetamol/internal/catalog"
	"paracetamol/tools/llama-acceptance/internal/models"
)

const maintenancePath = "tools/llama-acceptance/maintenance.json"
const anchor = "flash-next"
const bestEffort35B = "qwen4-35b-a3b"

var presets = models.CampaignPresets()

// This is a reviewed rotation record. It never grants catalog admission,
// authorizes experimental presets or substitutes for a fresh control.
type roster struct {
	Completed int      `json:"completed_updates"`
	Targets   []target `json:"targets"`
}

type target struct {
	Name       string   `json:"target"`
	Presets    []string `json:"presets"`
	Role       string   `json:"role"`
	Path       string   `json:"path"`
	Record     string   `json:"record"`
	Last       *fullRun `json:"last_full,omitempty"`
	Incomplete int      `json:"incomplete_full_update,omitempty"`
}

type fullRun struct {
	Update   int    `json:"update"`
	Source   string `json:"source"`
	Tree     string `json:"patched_tree"`
	Image    string `json:"image_sha256"`
	ROCm     string `json:"rocm"`
	Progress string `json:"progress_sha256"`
	Tuple    string `json:"tuple_sha256"`
	Status   string `json:"status"`
	Later    int    `json:"nonpass_attempts_after_routine"`
}

type extra struct {
	Target string `json:"target"`
	Scope  string `json:"scope"`
}

func (r roster) validate() error {
	if r.Completed < 0 || r.Completed+1 <= 0 {
		return fmt.Errorf("invalid number of completed updates")
	}
	seen, keys, represented := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, t := range r.Targets {
		if t.Name == "" || seen[t.Name] || len(t.Presets) == 0 || strings.TrimSpace(t.Path) == "" ||
			!strings.HasPrefix(t.Record, "docs/") || !strings.HasSuffix(t.Record, ".md") || filepath.Clean(t.Record) != t.Record {
			return fmt.Errorf("invalid or duplicate maintenance target %q", t.Name)
		}
		seen[t.Name] = true
		for _, key := range t.Presets {
			if key == "" || keys[key] {
				return fmt.Errorf("missing or duplicate maintenance preset %q", key)
			}
			keys[key] = true
		}
		switch t.Role {
		case "primary", "representative":
			represented[t.Path] = true
		case "shared", "experimental":
		default:
			return fmt.Errorf("unrecognized role %q for %s", t.Role, t.Name)
		}
		if t.Name == anchor && (t.Role != "primary" || !slices.Equal(t.Presets, []string{"plain", "dflash2"})) {
			return fmt.Errorf("regular Flash-Next plain and DFlash2 must stay primary")
		}
		if t.Name == bestEffort35B && (t.Role != "experimental" || !slices.Equal(t.Presets, []string{"qwen4", "mtp"}) || t.Last != nil) {
			return fmt.Errorf("Qwen4 35B remains best effort")
		}
		if t.Incomplete < 0 || t.Incomplete > r.Completed || t.Incomplete > 0 && (t.Name == bestEffort35B || t.Last != nil && t.Incomplete <= t.Last.Update) {
			return fmt.Errorf("invalid incomplete comparison for %s", t.Name)
		}
		if f := t.Last; f != nil && (f.Update <= 0 || f.Update > r.Completed || !hexID(f.Source, 40) || !hexID(f.Tree, 40) ||
			!hexID(f.Image, 64) || strings.TrimSpace(f.ROCm) == "" || !hexID(f.Progress, 64) ||
			!hexID(f.Tuple, 64) || f.Status != "COMPLETE" && f.Status != "REVIEW" || f.Later < 0 || f.Status == "COMPLETE" && f.Later > 0) {
			return fmt.Errorf("invalid last full comparison for %s", t.Name)
		}
	}
	if !seen[anchor] || !seen[bestEffort35B] {
		return fmt.Errorf("missing regular Flash-Next or Qwen4 35B maintenance policy")
	}
	for _, t := range r.Targets {
		if t.Role == "shared" && !represented[t.Path] {
			return fmt.Errorf("%s needs a primary or representative on path %q", t.Name, t.Path)
		}
	}
	return nil
}

// Replays use the frozen roster. Only a fresh selection requires the current
// checkout to describe every registered route exactly once.
func loadRoster(root string) (*roster, error) {
	var r roster
	if err := readRecord(filepath.Join(root, maintenancePath), &r); err != nil {
		return nil, err
	}
	if err := r.validate(); err != nil {
		return nil, err
	}
	remaining := models.CampaignPresets()
	for _, t := range r.Targets {
		info, err := os.Lstat(filepath.Join(root, t.Record))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("%s needs a tracked maintenance record at %s", t.Name, t.Record)
		}
		for i, key := range t.Presets {
			m, ok := remaining[key]
			if !ok || m.Target != t.Name || (m.Route == "off") != (i == 0) {
				return nil, fmt.Errorf("require the reviewed presets for %s, plain control first", t.Name)
			}
			delete(remaining, key)
		}
	}
	if len(remaining) != 0 {
		return nil, fmt.Errorf("classify all reviewed campaign presets in %s", maintenancePath)
	}
	return &r, nil
}

// Bind rotation credit to this model's inputs only. Adding another model
// must not reset its age. The broader live inventory is still checked in full.
func (t target) fingerprint(root string, c catalog.Catalog) (string, error) {
	type input struct {
		Preset    catalog.LlamaPreset
		Policy    catalog.SamplingPolicy
		Template  string
		Artifacts []catalog.Artifact
	}
	var inputs []input
	for _, key := range t.Presets {
		id := presets[key].Model
		if err := models.ValidatePreset(c, id); err != nil {
			return "", err
		}
		p := c.LlamaPresets[id]
		hash, err := templateDigest(root, p)
		if err != nil {
			return "", err
		}
		item := input{Preset: p, Policy: c.SamplingPolicies[p.SamplingPolicy], Template: hash}
		for _, artifact := range c.Bundles[p.Bundle].Artifacts {
			a := c.Artifacts[artifact]
			a.Description = "" // Editorial changes alone do not change the workload.
			item.Artifacts = append(item.Artifacts, a)
		}
		inputs = append(inputs, item)
	}
	data, err := json.Marshal(inputs)
	if err != nil {
		return "", err
	}
	return sha(data), nil
}

func templateDigest(root string, p catalog.LlamaPreset) (string, error) {
	file := strings.TrimSuffix(p.ChatTemplate, ".jinja") + ".jinja"
	return digest(filepath.Join(root, "applications", "llama-cpp", "chat-templates", file))
}

func (r roster) fingerprints(root string, c catalog.Catalog, groups []group) (map[string]string, error) {
	result := map[string]string{}
	for _, t := range r.Targets {
		if !slices.ContainsFunc(groups, func(g group) bool { return slices.Contains(t.Presets, g.Preset) }) {
			continue
		}
		hash, err := t.fingerprint(root, c)
		if err != nil {
			return nil, err
		}
		if t.Last != nil && t.Last.Tuple != hash {
			return nil, fmt.Errorf("%s inputs changed since its last full comparison. Review admission and reset its rotation record", t.Name)
		}
		result[t.Name] = hash
	}
	return result, nil
}

// Plan the same selection for an offline estimate and for prepared builds.
// Nothing here looks for installed weights or probes an inference host.
func scope(root string, s spec, mode scopeMode) (plan, error) {
	r, err := loadRoster(root)
	if err != nil {
		return plan{}, err
	}
	p := plan{Schema: planSchema, Spec: s, Maintenance: r}
	p.Groups, err = p.schedule(mode)
	if err != nil {
		return plan{}, err
	}
	c, err := catalog.Load(filepath.Join(root, "catalog", "catalog.json"))
	if err != nil {
		return plan{}, err
	}
	p.Tuples, err = r.fingerprints(root, c, p.Groups)
	return p, err
}

func (p plan) validTuples() bool {
	if p.Schema != planSchema {
		return p.Tuples == nil
	}
	n := 0
	for _, t := range p.Maintenance.Targets {
		if slices.ContainsFunc(p.Groups, func(g group) bool { return slices.Contains(t.Presets, g.Preset) }) {
			if hash := p.Tuples[t.Name]; !hexID(hash, 64) || t.Last != nil && hash != t.Last.Tuple {
				return false
			}
			n++
		}
	}
	return len(p.Tuples) == n
}
