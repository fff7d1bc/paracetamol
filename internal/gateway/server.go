package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"paracetamol/internal/config"
	"paracetamol/internal/hostdoctor"
	"paracetamol/internal/identity"
	"paracetamol/internal/textmodel"
)

const (
	MaxRequestBytes = 16 * 1024 * 1024
	QueueLimit      = 64
	StatusSchema    = "paracetamol.gateway-status.v7"
	IdentityHeader  = "X-Paracetamol-Gateway"
	IdentityValue   = "paracetamol.gateway.v1"
	InstanceHeader  = "X-Paracetamol-Instance-ID"
)

type Server struct {
	registry        Registry
	scheduler       *Scheduler
	transport       *http.Transport
	residencyClient *http.Client
	log             io.Writer
	started         time.Time
	instanceID      string
	accepting       atomic.Bool
	nextRequestID   atomic.Uint64
	requests        requestLedger
	resources       func() hostdoctor.ResourceSnapshot
	auth            bearerAuth
	llamaSlots      int
	stats           *Statistics
}

type ServerOptions struct {
	// InstanceID binds the production container lifecycle to HTTP reports. Empty
	// selects a fresh identity for servers without managed backend containers.
	InstanceID string
	Resources  func() hostdoctor.ResourceSnapshot
	APIKey     string
	LlamaSlots int
	Statistics *Statistics
}

type Status struct {
	Schema                string                       `json:"schema"`
	Gateway               string                       `json:"gateway"`
	InventoryFingerprint  string                       `json:"inventory_fingerprint"`
	StartedAt             string                       `json:"started_at"`
	InstanceID            string                       `json:"instance_id"`
	Applications          []string                     `json:"applications"`
	Models                []StatusModel                `json:"models"`
	Scheduler             SchedulerStatus              `json:"scheduler"`
	Usage                 UsageSummary                 `json:"usage"`
	RecentRequests        []RequestRecord              `json:"recent_requests,omitempty"`
	Resources             *hostdoctor.ResourceSnapshot `json:"resources,omitempty"`
	AuthenticationEnabled bool                         `json:"authentication_enabled"`
}

type StatusModel struct {
	ID                string        `json:"id"`
	Application       string        `json:"application"`
	ConfiguredContext int64         `json:"configured_context"`
	State             ModelState    `json:"state"`
	Runtime           *ModelRuntime `json:"runtime,omitempty"`
	Diagnostic        string        `json:"diagnostic,omitempty"`
}

type ModelRuntime struct {
	Context         *int64  `json:"context,omitempty"`
	TrainingContext *int64  `json:"training_context,omitempty"`
	Parameters      *uint64 `json:"parameters,omitempty"`
	ModelBytes      *uint64 `json:"model_bytes,omitempty"`
	Quantization    string  `json:"quantization,omitempty"`
}

func NewServer(registry Registry, scheduler *Scheduler, log io.Writer, options ServerOptions) (*Server, error) {
	if options.LlamaSlots == 0 {
		options.LlamaSlots = config.DefaultLlamaSlots
	}
	if options.LlamaSlots < 1 || options.LlamaSlots > 64 {
		return nil, fmt.Errorf("llama.cpp request slots must be between 1 and 64")
	}
	if scheduler == nil || len(registry.Models) == 0 {
		return nil, fmt.Errorf("gateway server requires a scheduler and model inventory")
	}
	if log == nil {
		log = os.Stderr
	}
	auth, err := newBearerAuth(options.APIKey)
	if err != nil {
		return nil, err
	}
	sharedLog := atomicLogWriter(log)
	instanceID := options.InstanceID
	if instanceID == "" {
		instanceID, err = NewInstanceID()
		if err != nil {
			return nil, err
		}
	} else if !ValidInstanceID(instanceID) {
		return nil, fmt.Errorf("invalid gateway instance identity")
	}
	transport := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DialContext:       (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2: false, MaxIdleConns: 32, MaxIdleConnsPerHost: 16, IdleConnTimeout: 90 * time.Second,
	}
	residencyTransport := transport.Clone()
	residencyTransport.Proxy = nil
	server := &Server{
		registry: registry, scheduler: scheduler, log: sharedLog, started: time.Now().UTC(), instanceID: instanceID, transport: transport,
		resources:       options.Resources,
		llamaSlots:      options.LlamaSlots,
		stats:           options.Statistics,
		auth:            auth,
		residencyClient: &http.Client{Transport: residencyTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	server.accepting.Store(true)
	return server, nil
}

// NewInstanceID returns process-local correlation, not a secret or a durable
// host identifier. Production passes the same value to its lifecycle/server.
func NewInstanceID() (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("cannot initialize gateway request identity: %w", err)
	}
	return hex.EncodeToString(nonce[:]), nil
}

func ValidInstanceID(id string) bool {
	if len(id) != 32 || strings.Trim(id, "0") == "" {
		return false
	}
	for _, value := range id {
		if !(value >= '0' && value <= '9' || value >= 'a' && value <= 'f') {
			return false
		}
	}
	return true
}

func (server *Server) BeginShutdown() {
	server.accepting.Store(false)
	server.transport.CloseIdleConnections()
	if transport, ok := server.residencyClient.Transport.(*http.Transport); ok {
		transport.CloseIdleConnections()
	}
}

func (server *Server) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Server", identity.CommandName+"/"+identity.Version)
	writer.Header().Set(IdentityHeader, IdentityValue)
	writer.Header().Set(InstanceHeader, server.instanceID)
	if server.serveWeb(writer, request) {
		return
	}
	// Apply the same policy on loopback and LAN, before reading any request
	// body, exposing inventory/status, or touching the scheduler. Only the
	// generic web document and exact embedded assets above are public.
	if !server.auth.allow(writer, request) {
		return
	}
	switch {
	case request.Method == http.MethodGet && request.URL.Path == "/paracetamol/v1/ui":
		server.webData(writer, request)
	case request.Method == http.MethodGet && request.URL.Path == "/health":
		server.health(writer)
	case request.Method == http.MethodGet && request.URL.Path == "/v1/models":
		server.models(writer)
	case request.Method == http.MethodGet && request.URL.Path == "/paracetamol/v1/status":
		server.status(writer, request)
	case request.Method == http.MethodGet && strings.HasPrefix(request.URL.Path, requestReportPath):
		server.requestReport(writer, request)
	case request.Method == http.MethodGet && request.URL.Path == "/paracetamol/v1/statistics":
		server.statistics(writer, request)
	case request.Method == http.MethodGet && (request.URL.Path == makiConfigPath+"providers.toml" || request.URL.Path == makiConfigPath+"init.lua"):
		server.makiConfig(writer, request)
	case request.Method == http.MethodPost && request.URL.Path == "/v1/chat/completions":
		server.chat(writer, request)
	default:
		writeAPIError(writer, http.StatusNotFound, "not_found_error", "not_found", "File Not Found")
	}
}

func engineLabel(application string) string {
	if application == string(textmodel.BackendLlamaCPP) {
		return "llama.cpp"
	}
	return application
}

func (server *Server) health(writer http.ResponseWriter) {
	if !server.accepting.Load() {
		writeJSON(writer, http.StatusServiceUnavailable, map[string]string{"status": "shutting_down"})
		return
	}
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func (server *Server) models(writer http.ResponseWriter) {
	data := make([]map[string]any, 0, len(server.registry.Models))
	for _, model := range server.registry.Models {
		data = append(data, map[string]any{"id": model.ID, "object": "model", "created": 0, "owned_by": "paracetamol"})
	}
	writeJSON(writer, http.StatusOK, map[string]any{"object": "list", "data": data})
}

func (server *Server) status(writer http.ResponseWriter, request *http.Request) {
	recentLimit, err := recentRequestLimit(request.URL.RawQuery)
	if err != nil {
		writeAPIError(writer, http.StatusBadRequest, "invalid_request_error", "invalid_requests", err.Error())
		return
	}
	schedulerStatus, err := server.scheduler.Status(request.Context())
	if err != nil && !errors.Is(err, ErrShuttingDown) {
		writeAPIError(writer, http.StatusServiceUnavailable, "gateway_error", "status_unavailable", "Gateway status is unavailable")
		return
	}
	if schedulerStatus.LastError != "" {
		schedulerStatus.LastError = "backend operation failed; inspect gateway stderr"
	}
	applications := []string{}
	seen := map[string]bool{}
	for _, model := range server.registry.Models {
		if !seen[model.Application] {
			seen[model.Application] = true
			applications = append(applications, model.Application)
		}
	}
	gatewayState := "ready"
	if !server.accepting.Load() {
		gatewayState = "shutting_down"
	}
	recentRequests, usage := server.requests.Snapshot(recentLimit)
	var resources *hostdoctor.ResourceSnapshot
	if server.resources != nil {
		snapshot := server.resources()
		resources = &snapshot
	}
	writeJSON(writer, http.StatusOK, Status{
		Schema: StatusSchema, Gateway: gatewayState, InventoryFingerprint: server.registry.Fingerprint,
		StartedAt: server.started.Format(time.RFC3339), InstanceID: server.instanceID, Applications: applications,
		Models: server.modelStatus(request.Context(), schedulerStatus), Scheduler: schedulerStatus, Usage: usage,
		RecentRequests: recentRequests, Resources: resources, AuthenticationEnabled: server.auth.enabled,
	})
}

func (server *Server) chat(writer http.ResponseWriter, request *http.Request) {
	started := time.Now()
	record := RequestRecord{
		ID: fmt.Sprintf("r%s-%016x", server.instanceID, server.nextRequestID.Add(1)), SessionID: requestSessionID(request), Peer: requestPeer(request),
		UserAgent: boundedText(request.UserAgent(), maxObservedTextRunes), StartedAt: started.UTC().Format(time.RFC3339Nano),
		Completion: CompletionMetadata{Observation: CompletionUnavailable},
	}
	writer.Header().Set(RequestIDHeader, record.ID)
	server.requests.Track(record, "receiving")
	defer server.requests.Untrack(record.ID)
	reject := func(status int, outcome RequestOutcome, kind, code, message string) {
		writeAPIError(writer, status, kind, code, message)
		record.Outcome, record.HTTPStatus = outcome, status
		server.completeRequest(&record, started, time.Time{}, time.Time{})
		logLine(server.log, "gateway | request %s reject outcome=%s session=%s status=%d model=%s peer=%s total=%dms",
			record.ID, outcome, firstNonEmptyLog(record.SessionID, "none"), status, firstNonEmptyLog(record.Model, "unknown"), firstNonEmptyLog(record.Peer, "unknown"), record.Timing.TotalMilliseconds)
	}
	if !server.accepting.Load() {
		reject(http.StatusServiceUnavailable, OutcomeRejected, "gateway_error", "gateway_shutting_down", "Gateway is shutting down")
		return
	}
	body, err := io.ReadAll(io.LimitReader(request.Body, MaxRequestBytes+1))
	if err != nil {
		if request.Context().Err() != nil {
			record.Outcome = OutcomeCanceled
			server.completeRequest(&record, started, time.Time{}, time.Time{})
			logLine(server.log, "gateway | request %s finish outcome=%s status=0 total=%dms", record.ID, record.Outcome, record.Timing.TotalMilliseconds)
			return
		}
		reject(http.StatusBadRequest, OutcomeRejected, "invalid_request_error", "invalid_body", "Request body could not be read")
		return
	}
	if len(body) > MaxRequestBytes {
		reject(http.StatusRequestEntityTooLarge, OutcomeRejected, "invalid_request_error", "request_too_large", "Request body exceeds the gateway limit")
		return
	}
	observation, err := inspectRequest(body)
	if err != nil {
		reject(http.StatusBadRequest, OutcomeRejected, "invalid_request_error", "invalid_model", err.Error())
		return
	}
	record.Stream = observation.Stream
	record.Controls = observation.Controls
	model, ok := server.registry.Lookup(observation.Model)
	if !ok {
		running := server.registry.Application()
		if engine, known := server.registry.Foreign[observation.Model]; known && engine != "" && engine != running && running != "" {
			message := fmt.Sprintf("The gateway is serving %s; restart with %s to serve this model.",
				engineLabel(running), identity.Command("run", "gateway", "-a", engine))
			reject(http.StatusConflict, OutcomeRejected, "invalid_request_error", "engine_not_selected", message)
			return
		}
		reject(http.StatusNotFound, OutcomeRejected, "invalid_request_error", "model_not_found", "The requested model is not available")
		return
	}
	record.Model, record.Application = model.ID, model.Application
	if err := validateRequestMedia(body, model); err != nil {
		reject(http.StatusBadRequest, OutcomeRejected, "invalid_request_error", "invalid_media", err.Error())
		return
	}
	body, err = applySamplingDefaults(body, model, &record.Controls)
	if err != nil {
		reject(http.StatusBadRequest, OutcomeRejected, "invalid_request_error", "invalid_reasoning_controls", err.Error())
		return
	}
	logLine(server.log, "gateway | request %s start session=%s model=%s application=%s peer=%s stream=%t %s",
		record.ID, firstNonEmptyLog(record.SessionID, "none"), model.ID, model.Application, firstNonEmptyLog(record.Peer, "unknown"), record.Stream, controlsLogSummary(record.Controls))
	waitStarted := time.Now()
	server.requests.Track(record, "waiting")
	lease, err := server.scheduler.Acquire(request.Context(), Allocation(model.Backend))
	waitFinished := time.Now()
	if err != nil {
		switch {
		case errors.Is(err, context.Canceled):
			record.Outcome = OutcomeCanceled
		case errors.Is(err, ErrQueueFull):
			writeAPIError(writer, http.StatusServiceUnavailable, "gateway_error", "gateway_queue_full", "Gateway request queue is full")
			record.Outcome, record.HTTPStatus = OutcomeQueueFull, http.StatusServiceUnavailable
		case errors.Is(err, ErrShuttingDown):
			writeAPIError(writer, http.StatusServiceUnavailable, "gateway_error", "gateway_shutting_down", "Gateway is shutting down")
			record.Outcome, record.HTTPStatus = OutcomeRejected, http.StatusServiceUnavailable
		default:
			logLine(server.log, "gateway | request %s backend start %s: %v", record.ID, model.Application, err)
			writeAPIError(writer, http.StatusServiceUnavailable, "gateway_error", "backend_start_failed", "The selected model backend could not start")
			record.Outcome, record.HTTPStatus = OutcomeBackendStartFailed, http.StatusServiceUnavailable
		}
		server.completeRequest(&record, started, waitStarted, waitFinished)
		server.logRequestFinish(record)
		return
	}
	defer lease.Release()
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	// Early gateway errors use the header installed before body parsing. A
	// proxied response receives it through ModifyResponse instead; remove the
	// early copy so ReverseProxy's additive header transfer cannot duplicate it.
	writer.Header().Del(RequestIDHeader)
	observedWriter := &statusResponseWriter{ResponseWriter: writer}
	var observer *responseObserver
	proxyFailed := false
	proxy := httputil.NewSingleHostReverseProxy(lease.Upstream)
	originalDirector := proxy.Director
	proxy.Director = func(outgoing *http.Request) {
		originalDirector(outgoing)
		outgoing.Header.Del(SessionIDHeader)
		// Native replay sessions keep generating after HTTP disconnect and
		// require /v1/stream lifecycle routes that the gateway does not expose.
		outgoing.Header.Del("X-Conversation-ID")
		// Public gateway credentials are never backend credentials.
		outgoing.Header.Del("Authorization")
		outgoing.Header.Del("Proxy-Authorization")
	}
	proxy.Transport = server.transport
	proxy.FlushInterval = -1
	proxy.ModifyResponse = func(response *http.Response) error {
		// The public endpoint identifies the gateway, not whichever private
		// backend served this request.
		response.Header.Del("Server")
		response.Header.Del(IdentityHeader)
		response.Header.Del(InstanceHeader)
		response.Header.Set(RequestIDHeader, record.ID)
		if isEventStream(response.Header.Get("Content-Type")) {
			response.Header.Set("X-Accel-Buffering", "no")
		}
		observer = newResponseObserver(response.Header.Get("Content-Type"))
		response.Body = &observedBody{ReadCloser: response.Body, observer: observer}
		keepStreamingResponseAlive(response)
		return nil
	}
	proxy.ErrorHandler = func(output http.ResponseWriter, incoming *http.Request, proxyErr error) {
		if incoming.Context().Err() != nil {
			return
		}
		proxyFailed = true
		lease.Fail(proxyErr)
		logLine(server.log, "gateway | request %s proxy %s through %s: %v", record.ID, model.ID, model.Application, proxyErr)
		output.Header().Set(RequestIDHeader, record.ID)
		writeAPIError(output, http.StatusBadGateway, "gateway_error", "upstream_error", "The selected model backend disconnected")
	}
	upstreamStarted := time.Now()
	server.requests.Track(record, "upstream")
	proxyAborted := serveReverseProxy(proxy, observedWriter, request)
	upstreamFinished := time.Now()
	if proxyAborted && request.Context().Err() == nil {
		proxyFailed = true
		lease.Fail(errors.New("upstream response stream aborted"))
		logLine(server.log, "gateway | request %s proxy %s through %s: response stream aborted", record.ID, model.ID, model.Application)
	}
	if observer != nil {
		observation := observer.Finish()
		record.Tokens, record.BackendTimings = observation.Tokens, observation.Timings
		record.Completion = observation.Completion
		if !observation.FirstOutputAt.IsZero() && observedWriter.status >= 200 && observedWriter.status < 300 {
			milliseconds := elapsedMilliseconds(started, observation.FirstOutputAt)
			record.Timing.FirstOutputMilliseconds = &milliseconds
		}
	}
	record.HTTPStatus = observedWriter.status
	switch {
	case request.Context().Err() != nil:
		record.Outcome = OutcomeCanceled
	case proxyFailed || record.HTTPStatus >= http.StatusBadRequest:
		record.Outcome = OutcomeUpstreamError
	default:
		record.Outcome = OutcomeSucceeded
	}
	record.Timing.UpstreamMilliseconds = elapsedMilliseconds(upstreamStarted, upstreamFinished)
	server.completeRequest(&record, started, waitStarted, waitFinished)
	server.logRequestFinish(record)
	if proxyAborted {
		// Accounting must finish before net/http aborts the downstream stream.
		// Returning normally would turn truncated upstream data into a clean EOF.
		panic(http.ErrAbortHandler)
	}
}

// ReverseProxy uses http.ErrAbortHandler to terminate a response whose stream
// breaks after headers were committed. Defer that sentinel until chat has
// published its privacy-safe finish record, then re-panic to preserve broken
// downstream framing. Any unrelated panic remains a programming error.
func serveReverseProxy(proxy *httputil.ReverseProxy, writer http.ResponseWriter, request *http.Request) (aborted bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if recovered == http.ErrAbortHandler {
				aborted = true
				return
			}
			panic(recovered)
		}
	}()
	proxy.ServeHTTP(writer, request)
	return false
}

func recentRequestLimit(rawQuery string) (int, error) {
	if rawQuery == "" {
		return 0, nil
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil || len(values) != 1 || len(values["requests"]) != 1 {
		return 0, fmt.Errorf("status accepts only one requests query parameter")
	}
	limit, err := strconv.Atoi(values.Get("requests"))
	if err != nil || limit < 1 || limit > RecentRequestLimit {
		return 0, fmt.Errorf("requests must be from 1 through %d", RecentRequestLimit)
	}
	return limit, nil
}

func (server *Server) completeRequest(record *RequestRecord, started, waitStarted, waitFinished time.Time) {
	finished := time.Now()
	record.FinishedAt = finished.UTC().Format(time.RFC3339Nano)
	record.Timing.TotalMilliseconds = elapsedMilliseconds(started, finished)
	if !waitStarted.IsZero() && !waitFinished.IsZero() {
		record.Timing.GatewayWaitMilliseconds = elapsedMilliseconds(waitStarted, waitFinished)
	}
	server.requests.Add(*record)
	// Only frozen inventory identities may reach durable storage. Rejected,
	// arbitrary user-supplied model strings must never become persisted keys.
	if model, known := server.registry.Lookup(record.Model); known {
		persisted := *record
		persisted.Model, persisted.Application = model.ID, model.Application
		server.stats.Record(persisted)
	}
}

func (server *Server) logRequestFinish(record RequestRecord) {
	tokens := "unavailable"
	if record.Tokens.Input != nil || record.Tokens.Output != nil || record.Tokens.Cached != nil || record.Tokens.Reasoning != nil {
		tokens = fmt.Sprintf("in:%s,out:%s,cached:%s,reasoning:%s", tokenLogValue(record.Tokens.Input), tokenLogValue(record.Tokens.Output), tokenLogValue(record.Tokens.Cached), tokenLogValue(record.Tokens.Reasoning))
	}
	logLine(server.log, "gateway | request %s finish outcome=%s session=%s status=%d wait=%dms upstream=%dms total=%dms first-output=%sms tokens=%s",
		record.ID, record.Outcome, firstNonEmptyLog(record.SessionID, "none"), record.HTTPStatus, record.Timing.GatewayWaitMilliseconds,
		record.Timing.UpstreamMilliseconds, record.Timing.TotalMilliseconds, tokenLogValue(record.Timing.FirstOutputMilliseconds), tokens)
}

func tokenLogValue(value *int64) string {
	if value == nil {
		return "?"
	}
	return strconv.FormatInt(*value, 10)
}

func elapsedMilliseconds(start, finish time.Time) int64 {
	if start.IsZero() || finish.IsZero() || finish.Before(start) {
		return 0
	}
	return finish.Sub(start).Milliseconds()
}

func firstNonEmptyLog(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func writeAPIError(writer http.ResponseWriter, status int, kind, code, message string) {
	writeJSON(writer, status, map[string]any{"error": map[string]string{"message": message, "type": kind, "code": code}})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	encoded, err := json.Marshal(value)
	if err != nil {
		http.Error(writer, "internal error", http.StatusInternalServerError)
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_, _ = writer.Write(append(encoded, '\n'))
}
