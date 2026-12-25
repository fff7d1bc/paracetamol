package main

import "paracetamol/tools/llama-acceptance/internal/models"

// Flash-Next remains the primary source-update family. Optional tuples retain
// independent evidence. Qwen4 35B-A3B has its own effort matrix, speculation
// case and native oracle. Review new architectures independently.
const qwen4Family = models.Qwen4Policy

func isQwen4Model(model string) bool { return models.NativePolicy(model) == qwen4Family }

func isMTPModel(model string) bool {
	return isQwen4Model(model) && routeForModel(model) == "mtp"
}

func acceptedModel(model string) bool {
	_, ok := models.Lookup(model)
	return ok
}

// acceptanceEfforts returns the reviewed native effort matrix. Unknown models
// receive no default that could accidentally widen acceptance coverage.
func acceptanceEfforts(model string) []string {
	return models.Efforts(model)
}

func routeForModel(model string) string {
	preset, _ := models.Lookup(model)
	return preset.Route
}
