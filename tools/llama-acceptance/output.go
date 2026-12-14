package main

import (
	"paracetamol/internal/atomicfile"
	"paracetamol/tools/llama-acceptance/internal/output"
)

func validateNewOutput(root, out string) (string, error) { return output.ValidateNew(root, out) }
func createOutput(root, out string) (string, error)      { return output.Create(root, out) }

func savePrivateJSON(path string, value any) error {
	return atomicfile.JSON(path, value, 0o600, atomicfile.Create)
}
