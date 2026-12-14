// Package smokereport defines the saved engine-smoke results shared by maintainer tools.
package smokereport

const Schema = "paracetamol.engine-smoke.v2"

type Case struct {
	Name       string   `json:"name"`
	Status     string   `json:"status"`
	Detail     string   `json:"detail,omitempty"`
	Duration   float64  `json:"duration_seconds"`
	RequestIDs []string `json:"request_ids,omitempty"`
	Failure    string   `json:"failure,omitempty"`
}

type Speculation struct {
	Status   string `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Requests int    `json:"requests"`
	Drafted  int64  `json:"draft_tokens"`
	Accepted int64  `json:"draft_accepted_tokens"`
}

type Report struct {
	Schema      string      `json:"schema"`
	Tool        string      `json:"tool"`
	Gateway     string      `json:"gateway"`
	Model       string      `json:"model"`
	Route       string      `json:"route"`
	Effort      string      `json:"effort"`
	Instance    string      `json:"instance_id"`
	Inventory   string      `json:"inventory_fingerprint"`
	Status      string      `json:"status"`
	StartedAt   string      `json:"started_at"`
	Duration    float64     `json:"duration_seconds"`
	Cases       []Case      `json:"cases"`
	Speculation Speculation `json:"speculation"`
}
