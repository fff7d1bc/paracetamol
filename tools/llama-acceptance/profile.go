package main

import "strings"

// The kit qualifies two reviewed model families. Flash-Next remains the
// source-update family; Qwen4 35B-A3B is a separate MoE content profile.
// A future Qwen4 dense or Flash family must add its own profile rather than
// sharing this family's effort matrix, speculation case or native oracle.
const qwen4Family = "qwen4-35b-a3b"

var qwen4Models = map[string]bool{
	"unsloth-qwen4-35b-a3b-ud-q8-k-xl":     true,
	"unsloth-qwen4-35b-a3b-ud-q8-k-xl-mtp": true,
}

// qwen4MTPDepth is the chosen embedded-head depth for each MTP preset. The
// depth screen writes the measured choice here so the native oracle rejects a
// resident, unified-allocation or wrong-depth child.
var qwen4MTPDepth = map[string]string{
	"unsloth-qwen4-35b-a3b-ud-q8-k-xl-mtp": "2",
}

func isQwen4Model(model string) bool { return qwen4Models[model] }

func isMTPModel(model string) bool {
	return isQwen4Model(model) && strings.HasSuffix(model, "-mtp")
}

func acceptedModel(model string) bool {
	return model == regularModel || model == regularModel+"-dflash2" ||
		model == regularModel+"-dflash2-copy" || isQwen4Model(model)
}

// acceptanceEfforts returns the measured native effort levels. The historical
// Flash-Next default stays low/medium/xhigh for callers that do not select a
// Qwen4 model.
func acceptanceEfforts(model string) []string {
	if isQwen4Model(model) {
		return []string{"low", "high", "xhigh"}
	}
	return []string{"low", "medium", "xhigh"}
}

func routeForModel(model string) string {
	if isMTPModel(model) {
		return "mtp"
	}
	if strings.HasSuffix(model, "-dflash2-copy") {
		return "dflash2-copy"
	}
	if strings.HasSuffix(model, "-dflash2") {
		return "dflash2"
	}
	return "off"
}
