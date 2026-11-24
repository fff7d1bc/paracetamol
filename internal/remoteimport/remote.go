// Package remoteimport resolves allowlisted provider metadata into one pinned
// local artifact. It never turns arbitrary URLs into downloader inputs.
package remoteimport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"paracetamol/internal/catalog"
	"paracetamol/internal/identity"
)

var shaPattern = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
var revisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var unsafeSlug = regexp.MustCompile(`[^a-z0-9._-]+`)

type Kind struct {
	ID, Label, Application, Target, Prefix string
	Suffixes                               []string
}

var Kinds = map[string]Kind{
	"llama-cpp:model": {"llama-cpp:model", "llama.cpp GGUF model", "llama-cpp", "llama-models", "imported", []string{".gguf"}},
}

type File struct {
	ID, Name string
	Size     int64
	SHA256   string
	Primary  bool
}
type Discovery struct {
	Provider, SourceURL, Title, Repository, Revision, DeclaredLicense string
	Files                                                             []File
}
type Plan struct {
	Discovery Discovery
	File      File
	Kind      Kind
	Artifact  catalog.Artifact
	Bundle    catalog.Bundle
	Pack      map[string]any
}

func Provider(raw string) (string, error) {
	parsed, err := normalizedURL(raw)
	if err != nil {
		return "", err
	}
	host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
	if host != "huggingface.co" {
		return "", fmt.Errorf("unsupported import host %q", host)
	}
	return "huggingface", nil
}

func Discover(ctx context.Context, raw, hfToken string) (Discovery, error) {
	if _, err := Provider(raw); err != nil {
		return Discovery{}, err
	}
	return discoverHF(ctx, raw, hfToken)
}

func CompatibleKinds(file File) []Kind {
	var result []Kind
	ids := make([]string, 0, len(Kinds))
	for id := range Kinds {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		kind := Kinds[id]
		if hasSuffix(file.Name, kind.Suffixes) {
			result = append(result, kind)
		}
	}
	return result
}

func CandidateKinds(file File) []Kind { return CompatibleKinds(file) }

func SelectFile(discovery Discovery, selector string) (File, error) {
	var matches []File
	for _, file := range discovery.Files {
		if file.ID == selector || file.Name == selector {
			matches = append(matches, file)
		}
	}
	if len(matches) != 1 {
		return File{}, fmt.Errorf("remote file %q did not select exactly one file", selector)
	}
	return matches[0], nil
}

func AutomaticFile(discovery Discovery) (File, bool) {
	if len(discovery.Files) == 1 {
		return discovery.Files[0], true
	}
	var values []File
	for _, file := range discovery.Files {
		if file.Primary {
			values = append(values, file)
		}
	}
	if len(values) == 1 {
		return values[0], true
	}
	return File{}, false
}

func SelectKind(identifier string, file File) (Kind, error) {
	kind, ok := Kinds[identifier]
	if !ok {
		return Kind{}, fmt.Errorf("unknown import type %q", identifier)
	}
	if !hasSuffix(file.Name, kind.Suffixes) {
		return Kind{}, fmt.Errorf("%s cannot install %q", kind.Label, file.Name)
	}
	return kind, nil
}

func BuildPlan(discovery Discovery, file File, kind Kind) (Plan, error) {
	if err := validatePlanInputs(discovery, file); err != nil {
		return Plan{}, err
	}
	compatible := false
	for _, item := range CompatibleKinds(file) {
		compatible = compatible || item.ID == kind.ID
	}
	if !compatible {
		return Plan{}, fmt.Errorf("%s cannot install %q", kind.Label, file.Name)
	}
	sourceIdentity := "hf-" + slug(strings.ReplaceAll(discovery.Repository, "/", "-"), 32) + "-" + file.SHA256[:12]
	source := catalog.Source{Provider: "huggingface", Repository: discovery.Repository, Revision: discovery.Revision, Path: file.ID}
	rawSource := map[string]any{"repository": discovery.Repository, "revision": discovery.Revision, "path": file.ID}
	id := "import-" + slug(sourceIdentity, 56) + "-" + slug(strings.ReplaceAll(kind.ID, ":", "-"), 32)
	destination := kind.Prefix + "/" + file.Name
	warning := identity.DisplayName + " imported this remote file on request but did not independently verify that its declared permissions cover the hosted bytes."
	license := catalog.License{SPDX: "NOASSERTION", Status: "unverified", URL: discovery.SourceURL, Warning: warning, UpstreamRepository: discovery.Repository, UpstreamLicense: discovery.DeclaredLicense, UpstreamLicenseURL: discovery.SourceURL}
	artifact := catalog.Artifact{ID: id, Description: file.Name + " from " + discovery.Title, Source: source, Target: kind.Target, Destination: destination, Size: file.Size, SHA256: file.SHA256, License: license}
	bundle := catalog.Bundle{ID: id, Description: file.Name + " imported from " + discovery.Provider, Application: kind.Application, Artifacts: []string{id}, Groups: []string{"all", "llama"}}
	pack := map[string]any{"schema_version": 2, "artifacts": map[string]any{id: map[string]any{"description": artifact.Description, "source": rawSource, "target": kind.Target, "destination": destination, "size": file.Size, "sha256": file.SHA256, "license": map[string]any{"spdx": "NOASSERTION", "status": "unverified", "url": discovery.SourceURL, "warning": warning, "upstream_repository": discovery.Repository, "upstream_license": discovery.DeclaredLicense, "upstream_license_url": discovery.SourceURL}}}, "bundles": map[string]any{id: map[string]any{"description": bundle.Description, "application": kind.Application, "artifacts": []string{id}, "groups": bundle.Groups}}}
	return Plan{Discovery: discovery, File: file, Kind: kind, Artifact: artifact, Bundle: bundle, Pack: pack}, nil
}

func PackBytes(plan Plan) ([]byte, error) {
	encoded, err := json.MarshalIndent(plan.Pack, "", "  ")
	return append(encoded, '\n'), err
}

func validatePlanInputs(discovery Discovery, file File) error {
	if discovery.Provider != "huggingface" {
		return fmt.Errorf("unsupported remote provider %q", discovery.Provider)
	}
	if _, err := normalizedURL(discovery.SourceURL); err != nil {
		return fmt.Errorf("invalid remote source URL: %w", err)
	}
	if file.Name == "" || path.Base(file.Name) != file.Name || !recognized(file.Name) || file.Size <= 0 || !shaPattern.MatchString(file.SHA256) || file.SHA256 != strings.ToLower(file.SHA256) {
		return fmt.Errorf("remote file metadata is invalid")
	}
	parts := strings.Split(discovery.Repository, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || !revisionPattern.MatchString(discovery.Revision) || !safeHFPath(file.ID) {
		return fmt.Errorf("Hugging Face discovery metadata is invalid")
	}
	return nil
}

func discoverHF(ctx context.Context, raw, token string) (Discovery, error) {
	repository, requestedRevision, requestedPath, err := hfIdentity(raw)
	if err != nil {
		return Discovery{}, err
	}
	repositoryParts := strings.Split(repository, "/")
	encodedRepository := url.PathEscape(repositoryParts[0]) + "/" + url.PathEscape(repositoryParts[1])
	endpoint := "https://huggingface.co/api/models/" + encodedRepository + "?blobs=true"
	if requestedRevision != "" {
		endpoint = "https://huggingface.co/api/models/" + encodedRepository + "/revision/" + url.PathEscape(requestedRevision) + "?blobs=true"
	}
	var metadata map[string]any
	if err := requestJSON(ctx, endpoint, token, "Hugging Face", &metadata); err != nil {
		return Discovery{}, err
	}
	revision, _ := metadata["sha"].(string)
	if !revisionPattern.MatchString(revision) {
		return Discovery{}, fmt.Errorf("Hugging Face did not resolve to a full commit")
	}
	var files []File
	if values, ok := metadata["siblings"].([]any); ok {
		for _, rawValue := range values {
			value, ok := rawValue.(map[string]any)
			if !ok {
				continue
			}
			filePath, _ := value["rfilename"].(string)
			if !recognized(filePath) || !safeHFPath(filePath) || requestedPath != "" && filePath != requestedPath {
				continue
			}
			lfs, _ := value["lfs"].(map[string]any)
			size, ok := jsonInt(lfs["size"])
			digest, _ := lfs["sha256"].(string)
			if !ok || size <= 0 || !shaPattern.MatchString(digest) {
				continue
			}
			files = append(files, File{ID: filePath, Name: path.Base(filePath), Size: size, SHA256: strings.ToLower(digest), Primary: requestedPath == filePath})
		}
	}
	if len(files) == 0 {
		return Discovery{}, fmt.Errorf("Hugging Face repository has no supported LFS model file")
	}
	license := "not declared by provider metadata"
	if card, ok := metadata["cardData"].(map[string]any); ok {
		if value, ok := card["license"].(string); ok && value != "" {
			license = value
		}
	}
	sourceURL := (&url.URL{Scheme: "https", Host: "huggingface.co", Path: "/" + repository + "/tree/" + revision}).String()
	if requestedPath != "" {
		sourceURL = (&url.URL{Scheme: "https", Host: "huggingface.co", Path: "/" + repository + "/blob/" + revision + "/" + requestedPath}).String()
	}
	return Discovery{Provider: "huggingface", SourceURL: sourceURL, Title: repository, Repository: repository, Revision: revision, DeclaredLicense: license, Files: files}, nil
}

func requestJSON(ctx context.Context, endpoint, token, provider string, target any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", identity.CommandName+"-content-import/1")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != "https" {
			return fmt.Errorf("refusing non-HTTPS metadata redirect")
		}
		if len(via) > 0 && next.URL.Hostname() != via[0].URL.Hostname() {
			next.Header.Del("Authorization")
		}
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		return nil
	}}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("%s metadata request failed: %w", provider, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("%s metadata request returned HTTP %d", provider, response.StatusCode)
	}
	const maximumMetadataSize = 16 * 1024 * 1024
	contents, err := io.ReadAll(io.LimitReader(response.Body, maximumMetadataSize+1))
	if err != nil {
		return fmt.Errorf("%s metadata response could not be read: %w", provider, err)
	}
	if len(contents) > maximumMetadataSize {
		return fmt.Errorf("%s metadata response exceeds %d bytes", provider, maximumMetadataSize)
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%s metadata response is invalid: %w", provider, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("%s metadata response contains trailing data", provider)
	}
	return nil
}

func normalizedURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Port() != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("content import requires a plain HTTPS provider URL")
	}
	return parsed, nil
}
func hfIdentity(raw string) (string, string, string, error) {
	parsed, err := normalizedURL(raw)
	if err != nil {
		return "", "", "", err
	}
	if strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.") != "huggingface.co" {
		return "", "", "", fmt.Errorf("unsupported Hugging Face host %q", parsed.Hostname())
	}
	var parts []string
	for _, item := range strings.Split(parsed.EscapedPath(), "/") {
		if item != "" {
			decoded, decodeErr := url.PathUnescape(item)
			if decodeErr != nil || decoded == "" || strings.Contains(decoded, "/") {
				return "", "", "", fmt.Errorf("Hugging Face URL contains an invalid path segment")
			}
			parts = append(parts, decoded)
		}
	}
	if len(parts) < 2 || parts[0] == "datasets" || parts[0] == "spaces" {
		return "", "", "", fmt.Errorf("Hugging Face URL must name a model repository")
	}
	if parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
		return "", "", "", fmt.Errorf("Hugging Face URL contains an unsafe repository path")
	}
	repository := parts[0] + "/" + parts[1]
	if len(parts) == 2 {
		return repository, "", "", nil
	}
	if len(parts) < 5 || parts[2] != "blob" && parts[2] != "resolve" {
		return "", "", "", fmt.Errorf("unsupported Hugging Face URL")
	}
	filePath := strings.Join(parts[4:], "/")
	if !safeHFPath(filePath) {
		return "", "", "", fmt.Errorf("unsafe Hugging Face path")
	}
	return repository, parts[3], filePath, nil
}
func jsonInt(value any) (int64, bool) {
	if number, ok := value.(json.Number); ok {
		parsed, err := number.Int64()
		return parsed, err == nil
	}
	number, ok := jsonNumber(value)
	if !ok || number != float64(int64(number)) {
		return 0, false
	}
	return int64(number), true
}
func jsonNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case json.Number:
		value, err := typed.Float64()
		return value, err == nil
	default:
		return 0, false
	}
}
func recognized(name string) bool { return hasSuffix(name, []string{".gguf"}) }

func safeHFPath(value string) bool {
	return value != "" && path.Clean(value) == value && !strings.HasPrefix(value, "/") && value != "." && !strings.HasPrefix(value, "../") && !strings.Contains(value, "/../")
}
func hasSuffix(name string, suffixes []string) bool {
	name = strings.ToLower(name)
	for _, suffix := range suffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}
func slug(value string, limit int) string {
	rendered := strings.Trim(unsafeSlug.ReplaceAllString(strings.ToLower(value), "-"), "._-")
	if len(rendered) > limit {
		rendered = strings.TrimRight(rendered[:limit], "._-")
	}
	if rendered == "" {
		return "content"
	}
	return rendered
}
