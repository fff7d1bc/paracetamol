package report

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"paracetamol/internal/benchmark"
	"paracetamol/tools/llama-acceptance/internal/contract"
)

var fullID = regexp.MustCompile(`^(sha256:)?[0-9a-f]{64}$`)

func equalJSON(a, b any) bool {
	x, e := json.Marshal(a)
	y, f := json.Marshal(b)
	return e == nil && f == nil && bytes.Equal(x, y)
}

// EvidenceFiles hashes bounded regular evidence, excluding its own final summary.
func EvidenceFiles(dir string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return fmt.Errorf("non-regular evidence path")
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "summary.json" {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		hash := sha256.New()
		n, copyErr := io.Copy(hash, io.LimitReader(file, 32*1024*1024+1))
		closeErr := file.Close()
		if copyErr != nil || closeErr != nil || n > 32*1024*1024 {
			return fmt.Errorf("cannot hash bounded evidence file")
		}
		files[filepath.ToSlash(rel)] = hex.EncodeToString(hash.Sum(nil))
		return nil
	})
	return files, err
}

// LoadSummary validates the frozen manifest and all saved evidence. Diagnostic
// inspection is explicit; allowing inspection never authorizes comparison.
func LoadSummary(dir string, allowDiagnostic bool) (Summary, error) {
	var result Summary
	path := filepath.Join(dir, "summary.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4*1024*1024 {
		return result, fmt.Errorf("run requires a bounded regular summary.json")
	}
	if err := benchmark.ReadJSON(path, &result, true); err != nil {
		return result, err
	}
	if result.Schema != contract.Version || result.Model == "" || len(result.Cases) == 0 || len(result.Fixtures) == 0 || len(result.Evidence) == 0 || !fullID.MatchString(result.ToolSHA256) {
		return result, fmt.Errorf("run lacks required suite/fixture/tool/evidence identities")
	}
	if result.Diagnostic && !allowDiagnostic {
		return result, fmt.Errorf("diagnostic enumeration runs cannot support acceptance comparison")
	}
	// The initial manifest precedes inference. In particular the tolerated
	// regression cannot be relabelled by editing only the final summary after
	// seeing candidate timings. Evidence hashing alone does not compare these
	// two semantic records, and is not an authenticity/signature mechanism.
	planPath := filepath.Join(dir, "manifest.json")
	planInfo, err := os.Lstat(planPath)
	if err != nil || !planInfo.Mode().IsRegular() || planInfo.Size() > 4*1024*1024 {
		return result, fmt.Errorf("run requires its bounded regular initial manifest.json")
	}
	var planned Summary
	if err := benchmark.ReadJSON(planPath, &planned, true); err != nil {
		return result, err
	}
	if !MatchesPlan(result, planned) {
		return result, fmt.Errorf("final summary differs from the predeclared manifest inputs")
	}
	if result.Status != contract.Worst(result.Cases) && !(result.Status == contract.Blocked && !result.Complete) {
		return result, fmt.Errorf("summary disagrees with individual case outcomes")
	}
	seen := map[string]bool{}
	for _, item := range result.Cases {
		if item.Name == "" || seen[item.Name] {
			return result, fmt.Errorf("duplicate or empty case identity")
		}
		seen[item.Name] = true
	}
	files, err := EvidenceFiles(dir)
	if err != nil || !equalJSON(files, result.Evidence) {
		return result, fmt.Errorf("run evidence is missing, changed or added since completion")
	}
	return result, nil
}

func MatchesPlan(final, planned Summary) bool {
	if planned.Complete || planned.FinishedAt != "" || planned.Status != contract.Blocked ||
		len(planned.Cases) != 0 || len(planned.Evidence) != 0 || planned.Error != "" {
		return false
	}
	// Strip only fields produced by execution. Any future input automatically
	// participates in the match without another field list to keep in sync.
	final.Complete, final.FinishedAt, final.Status, final.Error = false, "", contract.Blocked, ""
	final.Cases, final.Evidence = planned.Cases, planned.Evidence
	return equalJSON(final, planned)
}
