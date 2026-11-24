package content

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"paracetamol/internal/atomicfile"
	"paracetamol/internal/catalog"
	"paracetamol/internal/config"
	"paracetamol/internal/controlerr"
	"paracetamol/internal/identity"
	"paracetamol/internal/podman"
	"paracetamol/internal/process"
	"paracetamol/internal/storage"
	"paracetamol/internal/ui"
	"paracetamol/internal/verification"
)

type InstallOptions struct {
	Context        context.Context
	DataRoot       string
	Artifacts      []catalog.Artifact
	Image          string
	AcceptRisk     bool
	LocalMirror    string
	MoveFromMirror bool
	DryRun         bool
	Environment    map[string]string
	Runner         process.Runner
	Output         io.Writer
	// BeforeMutation publishes caller-owned metadata after validation and
	// approval, before preparing the data root or taking its mutation lock.
	// Dry runs and rejected plans never call it. Published metadata survives
	// later install failures so a caller can preserve a resumable import pack.
	BeforeMutation func() error
	// AfterInstall completes caller-owned publication and success reporting
	// after artifacts, receipts and staging cleanup, under the same mutation
	// reservation. It is not called for dry runs or failed installations.
	AfterInstall func() error
}

type InstallPlan struct {
	Statuses      []ArtifactStatus
	DownloadBytes int64
	VerifyBytes   int64
	Ready         int
	Risky         []catalog.Artifact
}

// Validate rejects destination collisions before callers publish install
// metadata or cross an interactive approval boundary.
func (plan InstallPlan) Validate() error {
	for _, status := range plan.Statuses {
		if status.State == Unexpected || status.State == SizeMismatch || status.State == HashMismatch {
			return controlerr.New("refusing to replace unexpected managed content: %s (%s)", status.Path, status.State)
		}
	}
	return nil
}

var downloaderSequence atomic.Uint64

func UniqueArtifacts(managed catalog.Catalog, bundles []catalog.Bundle) []catalog.Artifact {
	seen := make(map[string]bool)
	result := make([]catalog.Artifact, 0)
	for _, bundle := range bundles {
		for _, identifier := range bundle.Artifacts {
			if !seen[identifier] {
				seen[identifier] = true
				result = append(result, managed.Artifacts[identifier])
			}
		}
	}
	return result
}

func Plan(dataRoot string, artifacts []catalog.Artifact) (InstallPlan, error) {
	// Direct callers need the same ownership rule as catalog and pack loading;
	// two missing files must not become a partially installed collision.
	if err := catalog.ValidateArtifactDestinations(artifacts); err != nil {
		return InstallPlan{}, err
	}
	store, err := verification.Load(dataRoot)
	if err != nil {
		return InstallPlan{}, err
	}
	plan := InstallPlan{Statuses: make([]ArtifactStatus, 0, len(artifacts))}
	seenDownloads := make(map[string]bool)
	for _, artifact := range artifacts {
		status, inspectErr := InspectArtifact(store, dataRoot, artifact, false)
		if inspectErr != nil {
			return InstallPlan{}, inspectErr
		}
		plan.Statuses = append(plan.Statuses, status)
		switch status.State {
		case Verified:
			plan.Ready++
		case Unverified:
			plan.VerifyBytes += artifact.Size
		case Missing:
			key := downloadKey(artifact)
			if !seenDownloads[key] {
				seenDownloads[key] = true
				plan.DownloadBytes += downloadSize(artifact)
			}
			if artifact.License.Status != "verified" {
				plan.Risky = append(plan.Risky, artifact)
			}
		}
	}
	return plan, nil
}

func Install(options InstallOptions) error {
	if options.Context == nil {
		options.Context = context.Background()
	}
	if options.Runner == nil {
		options.Runner = process.OSRunner{}
	}
	if options.Output == nil {
		options.Output = io.Discard
	}
	if options.Image == "" {
		options.Image = config.ContentToolsImage
	}
	if err := ValidateLocalMirror(options.LocalMirror, options.DataRoot, options.MoveFromMirror); err != nil {
		return err
	}
	plan, err := Plan(options.DataRoot, options.Artifacts)
	if err != nil {
		return err
	}
	if err := plan.Validate(); err != nil {
		return err
	}
	if len(plan.Risky) > 0 && !options.AcceptRisk {
		return controlerr.New("selected missing content has unverified licensing; pass --acknowledge-license-risk after reviewing its catalog warnings")
	}
	if options.DryRun {
		return nil
	}
	if err := options.Context.Err(); err != nil {
		return err
	}
	if options.BeforeMutation != nil {
		if err := options.BeforeMutation(); err != nil {
			return err
		}
	}
	return WithMutation(options.Context, options.DataRoot, func() error {
		if err := installArtifacts(options); err != nil {
			return err
		}
		if err := options.Context.Err(); err != nil {
			return err
		}
		if options.AfterInstall != nil {
			return options.AfterInstall()
		}
		return nil
	})
}

// WithMutation reserves a data root for one complete content mutation,
// including caller-owned publication and reporting. Callers must validate
// their plan and obtain approvals first: this prepares an absent root.
// Workflow-only callers need no downloader/container checks; artifact installs
// retain those checks in installArtifacts under this same reservation.
func WithMutation(ctx context.Context, dataRoot string, mutate func() error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dataRoot, 0o755); err != nil {
		return fmt.Errorf("prepare data directory: %w", err)
	}
	lock, err := storage.AcquireMutationLock(dataRoot)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	return mutate()
}

func installArtifacts(options InstallOptions) error {
	client := podman.Client{Runner: options.Runner}
	// A killed launcher releases flock without necessarily stopping its child
	// container. Check before touching staging, even for offline-only reuse.
	if err := requireNoDownloaders(options.Context, client); err != nil {
		return err
	}

	store, err := verification.Load(options.DataRoot)
	if err != nil {
		return err
	}
	mirror, err := openMirror(options.LocalMirror, options.DataRoot, options.MoveFromMirror)
	if err != nil {
		return err
	}
	needsNetwork := false
	mirrorMatches := make(map[string]mirrorCandidate)
	for _, artifact := range options.Artifacts {
		status, inspectErr := InspectArtifact(store, options.DataRoot, artifact, false)
		if inspectErr != nil {
			return inspectErr
		}
		if status.State == Missing && !stagedPayloadReady(options.DataRoot, artifact) {
			candidate, findErr := mirror.find(options.Context, artifact, options.Output, options.Environment)
			if findErr != nil {
				return findErr
			}
			mirrorMatches[artifact.ID] = candidate
			if candidate.path == "" && !stagedDownloadReady(options.DataRoot, artifact) {
				needsNetwork = true
			}
		}
	}
	if needsNetwork {
		if err := client.RequireRootless(options.Context); err != nil {
			return err
		}
		present, err := client.Exists(options.Context, "image", options.Image)
		if err != nil {
			return err
		}
		if !present {
			return controlerr.New("content tools image not found: %s\n  Build it with: %s", options.Image, identity.Command("build", "content-tools"))
		}
	}
	completedStaging := make(map[string]bool)
	for index, artifact := range options.Artifacts {
		status, inspectErr := InspectArtifact(store, options.DataRoot, artifact, false)
		if inspectErr != nil {
			return inspectErr
		}
		if status.State == Verified {
			continue
		}
		if status.State == Unverified {
			terminal := ui.New(options.Output, options.Environment)
			fmt.Fprintf(options.Output, "\n%s SHA-256 for existing %s (%s)\n", terminal.Heading("Verifying"), artifact.Destination, humanBytes(artifact.Size))
			// Relabel the file and its managed directory chain before hashing.
			// chcon changes filesystem identity, so a newly written receipt must
			// describe the post-label file that containers actually mount.
			if err := prepareArtifactLabeling(options.Context, client, options.DataRoot, artifact, status.Path, true); err != nil {
				return err
			}
			progress := ui.NewProgress(options.Output, options.Environment, artifact.Size)
			progress.Update(artifact.Destination, index+1, len(options.Artifacts), 0, false)
			verified, verifyErr := VerifyArtifact(options.Context, store, options.DataRoot, artifact, func(hashed int64) {
				progress.Update(artifact.Destination, index+1, len(options.Artifacts), hashed, false)
			})
			if verifyErr == nil {
				progress.Update(artifact.Destination, index+1, len(options.Artifacts), artifact.Size, true)
			} else {
				progress.Finish()
			}
			if verifyErr != nil {
				return verifyErr
			}
			if verified.State != Verified {
				return controlerr.New("SHA-256 mismatch for existing managed content: %s", verified.Path)
			}
			continue
		}
		if status.State != Missing {
			return controlerr.New("managed content is not installable: %s (%s)", status.Path, status.State)
		}
		if err := installMissing(options, client, store, mirror, mirrorMatches[artifact.ID], artifact, index+1); err != nil {
			return err
		}
		completedStaging[stagingRoot(options.DataRoot, artifact)] = true
	}
	if err := store.Save(); err != nil {
		return err
	}
	for staging := range completedStaging {
		if err := storage.ValidateManagedParent(filepath.Join(staging, ".cleanup-boundary"), staging, options.DataRoot, "completed staging"); err != nil {
			return err
		}
		if err := os.RemoveAll(staging); err != nil {
			return fmt.Errorf("remove completed staging %s: %w", staging, err)
		}
	}
	return nil
}

func requireNoDownloaders(ctx context.Context, client podman.Client) error {
	names, err := client.ManagedContainerNames(ctx, "")
	if err != nil {
		return err
	}
	for _, name := range names {
		labels, err := client.ContainerLabels(ctx, name)
		if err != nil {
			return err
		}
		if labels[podman.ManagedContainerLabel] == "true" && labels[podman.ManagedRoleLabel] == "download" {
			return controlerr.New("content downloader container still exists: %s\nConfirm that it is stale, then remove only that container and retry:\n  podman rm --force %s", name, name)
		}
	}
	return nil
}

func installMissing(options InstallOptions, client podman.Client, store *verification.Store, mirror localMirror, candidate mirrorCandidate, artifact catalog.Artifact, index int) error {
	payload := payloadPath(options.DataRoot, artifact)
	download := downloadPath(options.DataRoot, artifact)
	if err := storage.ValidateManagedParent(payload, stagingPartition(options.DataRoot, artifact), options.DataRoot, "staging"); err != nil {
		return err
	}
	if artifact.Source.ArchiveMember != "" {
		// Archive transport and extracted payload have different parents. Check
		// the transport path before a downloader can truncate an aliased ZIP.
		if err := storage.ValidateManagedParent(download, stagingPartition(options.DataRoot, artifact), options.DataRoot, "archive staging"); err != nil {
			return err
		}
		if info, err := os.Lstat(download); err == nil && !singleRegular(info) {
			return controlerr.New("staged archive is not a singly linked regular file: %s", download)
		} else if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if info, err := os.Lstat(payload); err == nil && !singleRegular(info) {
		return controlerr.New("staged payload is not a singly linked regular file: %s", payload)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(payload), 0o755); err != nil {
		return err
	}
	if !stagedPayloadReady(options.DataRoot, artifact) {
		if candidate.path != "" {
			terminal := ui.New(options.Output, options.Environment)
			action := "Copying"
			if mirror.move {
				action = "Moving"
			}
			fmt.Fprintf(options.Output, "%s local mirror file: %s\n", terminal.Heading(action), candidate.path)
			if err := mirror.materialize(candidate, payload); err != nil {
				return err
			}
		} else {
			if !stagedDownloadReady(options.DataRoot, artifact) {
				if artifact.Source.Provider == "civitai" && artifact.Source.RequiresAuth && options.Environment["CIVITAI_TOKEN"] == "" {
					return controlerr.New("CIVITAI_TOKEN is required to download %s", artifact.ID)
				}
				if err := (storage.Layout{Root: options.DataRoot}).PrepareDownloads(); err != nil {
					return err
				}
				if err := os.MkdirAll(filepath.Dir(download), 0o755); err != nil {
					return err
				}
				terminal := ui.New(options.Output, options.Environment)
				fmt.Fprintf(options.Output, "\n%s [%d/%d] %s (%s)\n", terminal.Heading("Downloading"), index, len(options.Artifacts), artifact.Destination, humanBytes(downloadSize(artifact)))
				containerName := identity.Container(fmt.Sprintf("download-%d-%d", os.Getpid(), downloaderSequence.Add(1)))
				command, err := downloadCommand(options, client, artifact, containerName)
				if err != nil {
					return err
				}
				command, launchID, err := podman.WithLaunchIdentity(command)
				if err != nil {
					return err
				}
				measurement := newDownloadMeasurement(stagingRoot(options.DataRoot, artifact), download, artifact)
				progress := ui.NewDownloadProgress(options.Output, options.Environment, downloadSize(artifact), artifact.Source.ArchiveMember != "")
				progress.Update(measurement.bytes(), false)
				type downloadResult struct {
					result process.Result
					err    error
				}
				completed := make(chan downloadResult, 1)
				go func() {
					result, runErr := options.Runner.Run(options.Context, process.Command{Name: command[0], Args: command[1:], Stdin: nil, Stdout: io.Discard})
					completed <- downloadResult{result: result, err: runErr}
				}()
				ticker := time.NewTicker(time.Second)
				var outcome downloadResult
			waiting:
				for {
					select {
					case outcome = <-completed:
						break waiting
					case <-ticker.C:
						progress.Update(measurement.bytes(), false)
					}
				}
				ticker.Stop()
				progress.Update(measurement.bytes(), true)
				result, err := outcome.result, outcome.err
				if len(result.Stderr) > 0 {
					fmt.Fprint(options.Output, string(result.Stderr))
					if result.Stderr[len(result.Stderr)-1] != '\n' {
						fmt.Fprintln(options.Output)
					}
				}
				// A failed run may have lost a name conflict without creating any
				// container. Recover only this launch and remove its captured ID.
				cleanupErr := client.RemoveLaunchContainer(context.WithoutCancel(options.Context), containerName, "", "download", launchID, 0)
				if err != nil {
					if cleanupErr != nil {
						return fmt.Errorf("download process failed: %w; additionally could not remove %s: %v", err, containerName, cleanupErr)
					}
					return err
				}
				if result.Status != 0 {
					if cleanupErr != nil {
						return controlerr.New("download failed for %s (exit status %d); additionally could not remove %s: %v", artifact.Source.Path, result.Status, containerName, cleanupErr)
					}
					return controlerr.New("download failed for %s (exit status %d)", artifact.Source.Path, result.Status)
				}
				if cleanupErr != nil {
					return cleanupErr
				}
				if artifact.Source.ArchiveMember != "" {
					if err := recordArchiveCompletion(download, artifact.Source.ArchiveMaxSize); err != nil {
						return err
					}
				}
			}
			if artifact.Source.ArchiveMember != "" {
				if err := extractArchive(artifact, download, payload); err != nil {
					return err
				}
			}
		}
	}
	info, err := os.Lstat(payload)
	if err != nil || !info.Mode().IsRegular() || info.Size() != artifact.Size {
		return controlerr.New("downloader did not create the expected regular file: %s", payload)
	}
	// Prepare the final shared label before hashing. Besides changing ctime on
	// SELinux, this is an external mutation boundary: only bytes verified after
	// it returns may be published and receipted.
	if err := client.PrepareSharedContentLabel(options.Context, payload); err != nil {
		return err
	}
	labeled, err := os.Lstat(payload)
	if err != nil || !labeled.Mode().IsRegular() || labeled.Size() != artifact.Size {
		return controlerr.New("managed content changed while preparing its shared label: %s", payload)
	}
	fingerprint := fileIdentity(labeled)
	terminal := ui.New(options.Output, options.Environment)
	fmt.Fprintf(options.Output, "\n%s SHA-256 for %s (%s)\n", terminal.Heading("Verifying"), artifact.Destination, humanBytes(artifact.Size))
	progress := ui.NewProgress(options.Output, options.Environment, artifact.Size)
	progress.Update(artifact.Destination, index, len(options.Artifacts), 0, false)
	digest, err := fileSHA256Context(options.Context, payload, func(hashed int64) {
		progress.Update(artifact.Destination, index, len(options.Artifacts), hashed, false)
	})
	if err == nil {
		progress.Update(artifact.Destination, index, len(options.Artifacts), artifact.Size, true)
	} else {
		progress.Finish()
	}
	if err != nil {
		return err
	}
	if digest != artifact.SHA256 {
		quarantine := fmt.Sprintf("%s.invalid-%s", payload, digest[:12])
		if renameErr := os.Rename(payload, quarantine); renameErr != nil {
			return controlerr.New("SHA-256 mismatch for %s and cannot quarantine it: %v", payload, renameErr)
		}
		return controlerr.New("SHA-256 mismatch for %s; rejected bytes kept at %s", payload, quarantine)
	}
	hashed, err := os.Lstat(payload)
	if err != nil || !hashed.Mode().IsRegular() || fileIdentity(hashed) != fingerprint {
		return controlerr.New("managed content changed during verification: %s", payload)
	}
	destination := ArtifactPath(options.DataRoot, artifact)
	root := artifactRoot(options.DataRoot, artifact)
	if err := storage.ValidateManagedParent(destination, root, options.DataRoot, "content"); err != nil {
		return err
	}
	if _, err := os.Lstat(destination); err == nil {
		return controlerr.New("destination appeared during download; refusing to overwrite: %s", destination)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	// A freshly created directory inherits its parent's label, so repair the
	// whole managed chain before publishing. The staged file is already labeled.
	if err := prepareArtifactLabeling(options.Context, client, options.DataRoot, artifact, destination, false); err != nil {
		return err
	}
	if err := storage.ValidateManagedParent(destination, root, options.DataRoot, "content"); err != nil {
		return err
	}
	recheck, err := os.Lstat(payload)
	if err != nil || !recheck.Mode().IsRegular() || fileIdentity(recheck) != fingerprint {
		return controlerr.New("managed content changed after verification: %s", payload)
	}
	if err := os.Rename(payload, destination); err != nil {
		return fmt.Errorf("install %s: %w", destination, err)
	}
	installed, err := os.Lstat(destination)
	if err != nil || !installed.Mode().IsRegular() || fileObject(installed) != fileObject(recheck) {
		return controlerr.New("managed content changed during installation: %s", destination)
	}
	if err := store.Record(destination, artifact.Size, artifact.SHA256); err != nil {
		return err
	}
	fmt.Fprintf(options.Output, "%s %s\n", terminal.Success("Installed"), destination)
	return nil
}

type downloadFileSignature struct {
	size       int64
	modifiedNS int64
}

// downloadMeasurement follows only the requested payload and unambiguous HF
// partials that appeared or changed during this attempt. It intentionally does
// not sum the whole staging tree, where abandoned retry files may remain.
type downloadMeasurement struct {
	root     string
	target   string
	expected int64
	marker   string
	initial  map[string]downloadFileSignature
	active   map[string]bool
}

func newDownloadMeasurement(root, target string, artifact catalog.Artifact) *downloadMeasurement {
	measurement := &downloadMeasurement{root: root, target: target, expected: downloadSize(artifact), active: make(map[string]bool)}
	if artifact.Source.Provider == "huggingface" {
		measurement.marker = "." + artifact.SHA256 + "."
	}
	measurement.initial = measurement.partialSignatures()
	return measurement
}

func (measurement *downloadMeasurement) bytes() int64 {
	if size, ok := regularSize(measurement.target); ok {
		return min(size, measurement.expected)
	}
	current := measurement.partialSignatures()
	for path, signature := range current {
		if previous, ok := measurement.initial[path]; !ok || previous != signature {
			measurement.active[path] = true
		}
	}
	var largest int64
	for path := range measurement.active {
		if signature, ok := current[path]; ok && signature.size > largest {
			largest = signature.size
		}
	}
	return min(largest, measurement.expected)
}

func (measurement *downloadMeasurement) partialSignatures() map[string]downloadFileSignature {
	result := make(map[string]downloadFileSignature)
	if measurement.marker == "" {
		return result
	}
	relative, err := filepath.Rel(measurement.root, measurement.target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return result
	}
	cache := filepath.Join(measurement.root, ".cache", "huggingface", "download", filepath.Dir(relative))
	entries, err := os.ReadDir(cache)
	if err != nil {
		return result
	}
	for _, entry := range entries {
		if !strings.Contains(entry.Name(), measurement.marker) || !strings.HasSuffix(entry.Name(), ".incomplete") {
			continue
		}
		path := filepath.Join(cache, entry.Name())
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		result[path] = downloadFileSignature{size: info.Size(), modifiedNS: info.ModTime().UnixNano()}
	}
	return result
}

func regularSize(path string) (int64, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return 0, false
	}
	return info.Size(), true
}

func downloadCommand(options InstallOptions, client podman.Client, artifact catalog.Artifact, containerName string) ([]string, error) {
	relative, err := filepath.Rel(options.DataRoot, stagingRoot(options.DataRoot, artifact))
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("artifact staging escapes data directory")
	}
	local := "/storage/" + filepath.ToSlash(relative)
	command := []string{"podman", "run", "--rm", "--name", containerName, "--userns", "keep-id", "--umask", podman.CurrentUmask(), "--read-only", "--cap-drop", "all", "--security-opt", "no-new-privileges", "--pids-limit", "512", "--tmpfs", "/tmp:rw,nosuid,nodev,size=2g", "--volume", options.DataRoot + ":/storage" + client.SharedSELinuxVolumeSuffix(options.Context), "--env", "HOME=/storage/staging/.home", "--env", "XDG_CACHE_HOME=/storage/staging/.cache", "--env", "HF_HOME=/storage/staging/.cache/huggingface", "--env", "HF_HUB_DISABLE_TELEMETRY=1", "--env", "HF_HUB_DISABLE_PROGRESS_BARS=1", "--env", "HF_HUB_DISABLE_UPDATE_CHECK=1"}
	if options.Environment["HF_TOKEN"] != "" {
		command = append(command, "--env", "HF_TOKEN")
	}
	if options.Environment["CIVITAI_TOKEN"] != "" {
		command = append(command, "--env", "CIVITAI_TOKEN")
	}
	command = append(command, podman.ManagedArguments("", "download")...)
	if artifact.Source.Provider == "civitai" {
		url := artifact.Source.DownloadURL
		if url == "" {
			url = fmt.Sprintf("https://civitai.com/api/download/models/%d", artifact.Source.ModelVersionID)
		}
		command = append(command, "--entrypoint", "/opt/venv/bin/python", options.Image, "/opt/paracetamol/container_download.py", "--url", url, "--output", local+"/"+artifact.Source.Path)
		if artifact.Source.ArchiveMember != "" {
			command = append(command, "--maximum-size", fmt.Sprint(artifact.Source.ArchiveMaxSize))
		} else {
			command = append(command, "--expected-size", fmt.Sprint(artifact.Size))
		}
		command = append(command, "--token-env", "CIVITAI_TOKEN")
		return command, nil
	}
	return append(command, "--entrypoint", "/opt/venv/bin/hf", options.Image, "download", artifact.Source.Repository, artifact.Source.Path, "--revision", artifact.Source.Revision, "--local-dir", local, "--max-workers", "4"), nil
}

// prepareArtifactLabeling applies the shared content label to the artifact's
// managed root, every intermediate directory and, when asked, the file itself.
// A directory left with a per-container MCS category by another tool blocks all
// managed containers from traversing it, and the container-side check then
// reports a missing file. Ancestors above the managed root are container mount
// points, never traversed inside the container, and are left alone.
func prepareArtifactLabeling(ctx context.Context, client podman.Client, dataRoot string, artifact catalog.Artifact, destination string, includeFile bool) error {
	root := artifactRoot(dataRoot, artifact)
	if root == "" {
		return fmt.Errorf("unknown managed content target: %s", artifact.Target)
	}
	relative, err := filepath.Rel(root, destination)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("managed content path %s escapes its root %s", destination, root)
	}
	paths := make([]string, 0, 4)
	for directory := filepath.Dir(destination); ; directory = filepath.Dir(directory) {
		paths = append(paths, directory)
		if directory == root {
			break
		}
		if parent := filepath.Dir(directory); parent == directory {
			return fmt.Errorf("managed content path %s escapes its root %s", destination, root)
		}
	}
	if includeFile {
		paths = append([]string{destination}, paths...)
	}
	for _, path := range paths {
		if err := client.PrepareSharedContentLabel(ctx, path); err != nil {
			return err
		}
	}
	return nil
}

func artifactRoot(dataRoot string, artifact catalog.Artifact) string {
	layout := storage.Layout{Root: dataRoot}
	switch artifact.Target {
	case "models":
		return layout.ComfyModels()
	case "llama-models":
		return layout.LlamaModels()
	case "workflows":
		return filepath.Join(layout.Application("comfyui"), "user", "default", "workflows", "imported")
	default:
		return ""
	}
}

func stagingPartition(dataRoot string, artifact catalog.Artifact) string {
	application := "comfyui"
	if artifact.Target == "llama-models" {
		application = "llama-cpp"
	}
	return filepath.Join((storage.Layout{Root: dataRoot}).Staging(), application)
}

func stagingRoot(dataRoot string, artifact catalog.Artifact) string {
	root := stagingPartition(dataRoot, artifact)
	if artifact.Source.ArchiveMember == "" {
		return filepath.Join(root, artifact.ID)
	}
	identity := strings.Join([]string{artifact.Source.Provider, artifact.Source.Repository, artifact.Source.Revision, artifact.Source.Path, artifact.Source.DownloadURL}, "\x00")
	digest := sha256.Sum256([]byte(identity))
	return filepath.Join(root, ".archives", fmt.Sprintf("%x", digest))
}

func payloadPath(dataRoot string, artifact catalog.Artifact) string {
	root := stagingRoot(dataRoot, artifact)
	if artifact.Source.ArchiveMember != "" {
		return filepath.Join(root, ".extracted", artifact.ID, filepath.Base(artifact.Destination))
	}
	return filepath.Join(root, filepath.FromSlash(artifact.Source.Path))
}

func downloadPath(dataRoot string, artifact catalog.Artifact) string {
	return filepath.Join(stagingRoot(dataRoot, artifact), filepath.FromSlash(artifact.Source.Path))
}

func downloadSize(artifact catalog.Artifact) int64 {
	if artifact.Source.ArchiveMaxSize > 0 {
		return artifact.Source.ArchiveMaxSize
	}
	return artifact.Size
}

func downloadKey(artifact catalog.Artifact) string {
	if artifact.Source.ArchiveMember != "" {
		return strings.Join([]string{artifact.Source.Provider, artifact.Source.Repository, artifact.Source.Revision, artifact.Source.Path}, "\x00")
	}
	return artifact.ID
}

func stagedPayloadReady(dataRoot string, artifact catalog.Artifact) bool {
	info, err := os.Lstat(payloadPath(dataRoot, artifact))
	return err == nil && info.Mode().IsRegular() && info.Size() == artifact.Size
}

func stagedDownloadReady(dataRoot string, artifact catalog.Artifact) bool {
	path := downloadPath(dataRoot, artifact)
	info, err := os.Lstat(path)
	if err != nil || !singleRegular(info) {
		return false
	}
	if artifact.Source.ArchiveMember != "" {
		if info.Size() <= 0 || info.Size() > artifact.Source.ArchiveMaxSize {
			return false
		}
		marker := path + ".complete"
		if status, err := os.Lstat(marker); err == nil && singleRegular(status) && status.Size() < 1024 {
			if contents, err := os.ReadFile(marker); err == nil && string(contents) == fileIdentity(info) {
				return true
			}
		}
		// Older downloads have no completion marker. A readable ZIP central
		// directory supplies the validation boundary; a nonempty prefix does not.
		reader, err := zip.OpenReader(path)
		if err != nil {
			return false
		}
		return reader.Close() == nil
	}
	return info.Size() == artifact.Size
}

func recordArchiveCompletion(path string, maximumSize int64) error {
	handle, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer handle.Close()
	if err := handle.Sync(); err != nil {
		return err
	}
	info, err := handle.Stat()
	if err != nil {
		return err
	}
	if !singleRegular(info) || info.Size() <= 0 || info.Size() > maximumSize {
		return controlerr.New("downloader did not create the expected bounded archive: %s", path)
	}
	// Record transfer completion independently of member validation. A complete
	// but changed archive must remain available for review, not be redownloaded
	// every time its pinned member or layout fails validation.
	return atomicfile.Write(path+".complete", []byte(fileIdentity(info)), 0o644, atomicfile.ReplaceRegular)
}

func extractArchive(artifact catalog.Artifact, archive, destination string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("inspect archive %s: %w", archive, err)
	}
	defer reader.Close()
	var matches []*zip.File
	for _, file := range reader.File {
		if file.Name == artifact.Source.ArchiveMember {
			matches = append(matches, file)
		}
	}
	if len(matches) != 1 || matches[0].FileInfo().IsDir() || !matches[0].Mode().IsRegular() {
		return controlerr.New("source archive layout changed: expected one regular member %q", artifact.Source.ArchiveMember)
	}
	if int64(matches[0].UncompressedSize64) != artifact.Size {
		return controlerr.New("source archive member changed size: %q", artifact.Source.ArchiveMember)
	}
	input, err := matches[0].Open()
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	temporary := destination + ".partial"
	output, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		if removeErr := os.Remove(temporary); removeErr != nil {
			return removeErr
		}
		output, err = os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	}
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(output, io.LimitReader(input, artifact.Size+1))
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil || written != artifact.Size {
		_ = os.Remove(temporary)
		return controlerr.New("source archive member changed while extracting %q", artifact.Source.ArchiveMember)
	}
	if err := os.Rename(temporary, destination); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

type localMirror struct {
	root     string
	move     bool
	byName   map[string][]string
	digests  map[string]string
	reserved map[string]bool
	// Narrow transfer boundaries permit deterministic replacement/interruption
	// checks without real cross-device mounts or concurrent timing guesses.
	rename  func(string, string) error
	copy    func(io.Writer, io.Reader) (int64, error)
	publish func(string, string, os.FileMode, atomicfile.Policy) error
}

// A pathname or matching bytes alone cannot authorize removing a mirror file:
// retain the identity observed around hashing through the final mutation.
type mirrorCandidate struct {
	path, identity, sha256 string
	size                   int64
}

// ValidateLocalMirror checks only the roots, without indexing or hashing mirror
// content. Callers may use it before approval and during a non-mutating preview.
func ValidateLocalMirror(root, dataRoot string, move bool) error {
	_, err := resolveLocalMirror(root, dataRoot, move)
	return err
}

func resolveLocalMirror(root, dataRoot string, move bool) (string, error) {
	if root == "" {
		if move {
			return "", controlerr.Usage("--local-mirror-move requires --local-mirror")
		}
		return "", nil
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", controlerr.New("cannot access local mirror %s: %v", root, err)
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", controlerr.New("cannot access local mirror %s: %v", root, err)
	}
	if !info.IsDir() {
		return "", controlerr.New("local mirror is not a directory: %s", root)
	}
	data, err := storage.ResolveDataRoot(dataRoot)
	if err != nil {
		return "", err
	}
	if withinPath(data, resolved) || withinPath(resolved, data) {
		return "", controlerr.New("local mirror and active data directory must not overlap")
	}
	return resolved, nil
}

func openMirror(root, dataRoot string, move bool) (localMirror, error) {
	// Revalidate after approval and the downloader interlock; preview validation
	// does not freeze either root or replace materialization's parent checks.
	resolved, err := resolveLocalMirror(root, dataRoot, move)
	if err != nil {
		return localMirror{}, err
	}
	if resolved == "" {
		return localMirror{}, nil
	}
	index := make(map[string][]string)
	err = filepath.WalkDir(resolved, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			index[entry.Name()] = append(index[entry.Name()], path)
		}
		return nil
	})
	if err != nil {
		return localMirror{}, err
	}
	for name := range index {
		sort.Strings(index[name])
	}
	return localMirror{root: resolved, move: move, byName: index, digests: make(map[string]string), reserved: make(map[string]bool)}, nil
}

func (mirror *localMirror) find(ctx context.Context, artifact catalog.Artifact, output io.Writer, environment map[string]string) (mirrorCandidate, error) {
	if mirror.root == "" {
		return mirrorCandidate{}, nil
	}
	names := []string{artifact.SHA256, filepath.Base(artifact.Destination), filepath.Base(artifact.Source.Path)}
	checked := make(map[string]bool)
	for _, name := range names {
		for _, candidate := range mirror.byName[name] {
			if checked[candidate] || mirror.reserved[candidate] {
				continue
			}
			checked[candidate] = true
			info, err := os.Lstat(candidate)
			if err != nil || !singleRegular(info) || info.Size() != artifact.Size {
				continue
			}
			if err := storage.ValidateManagedParent(candidate, mirror.root, mirror.root, "local mirror"); err != nil {
				return mirrorCandidate{}, err
			}
			fingerprint := fileIdentity(info)
			digest, ok := mirror.digests[fingerprint]
			if !ok {
				terminal := ui.New(output, environment)
				fmt.Fprintf(output, "\n%s local mirror candidate %s (%s)\n", terminal.Heading("Checking"), candidate, humanBytes(artifact.Size))
				progress := ui.NewProgress(output, environment, artifact.Size)
				progress.Update(filepath.Base(candidate), 1, 1, 0, false)
				digest, err = fileSHA256Context(ctx, candidate, func(hashed int64) {
					progress.Update(filepath.Base(candidate), 1, 1, hashed, false)
				})
				if err == nil {
					progress.Update(filepath.Base(candidate), 1, 1, artifact.Size, true)
				} else {
					progress.Finish()
					if errors.Is(err, context.Canceled) {
						return mirrorCandidate{}, err
					}
					continue
				}
			}
			current, err := os.Lstat(candidate)
			if err != nil || !singleRegular(current) || fileIdentity(current) != fingerprint {
				return mirrorCandidate{}, controlerr.New("local mirror source changed during verification: %s", candidate)
			}
			mirror.digests[fingerprint] = digest
			if digest == artifact.SHA256 {
				if mirror.move {
					mirror.reserved[candidate] = true
				}
				return mirrorCandidate{path: candidate, identity: fingerprint, sha256: digest, size: artifact.Size}, nil
			}
		}
	}
	return mirrorCandidate{}, nil
}

func (mirror localMirror) validateCandidate(candidate mirrorCandidate) error {
	source := candidate.path
	if err := storage.ValidateManagedParent(source, mirror.root, mirror.root, "local mirror"); err != nil {
		return err
	}
	current, err := os.Lstat(source)
	if err != nil || !singleRegular(current) || candidate.identity == "" || fileIdentity(current) != candidate.identity {
		return controlerr.New("local mirror source changed since verification: %s", source)
	}
	return nil
}

func (mirror localMirror) materialize(candidate mirrorCandidate, destination string) error {
	source := candidate.path
	if err := mirror.validateCandidate(candidate); err != nil {
		return err
	}
	input, err := os.OpenFile(source, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer input.Close()
	original, err := input.Stat()
	if err != nil {
		return err
	}
	if !singleRegular(original) || fileIdentity(original) != candidate.identity {
		return controlerr.New("local mirror source changed since verification: %s", source)
	}
	// Older installs copied directly to the payload. Only an incomplete,
	// unaliased regular file may be replaced after a complete new copy exists.
	if existing, err := os.Lstat(destination); err == nil {
		if !singleRegular(existing) || existing.Size() >= original.Size() {
			return controlerr.New("refusing to replace unexpected mirror staging: %s", destination)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if mirror.move {
		if err := mirror.validateCandidate(candidate); err != nil {
			return err
		}
		rename := mirror.rename
		if rename == nil {
			rename = os.Rename
		}
		if err := rename(source, destination); err == nil {
			return nil
		} else if !errors.Is(err, syscall.EXDEV) {
			return err
		}
	}
	output, err := os.CreateTemp(filepath.Dir(destination), ".mirror-*.partial")
	if err != nil {
		return err
	}
	copyFile := mirror.copy
	if copyFile == nil {
		copyFile = io.Copy
	}
	digest := sha256.New()
	written, copyErr := copyFile(io.MultiWriter(output, digest), input)
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	if written != candidate.size || fmt.Sprintf("%x", digest.Sum(nil)) != candidate.sha256 {
		return controlerr.New("local mirror source content changed during copying: %s", source)
	}
	if err := mirror.validateCandidate(candidate); err != nil {
		return err
	}
	// A killed copy leaves only a scratch file; the payload name is published
	// atomically and retries can replace an old interrupted direct copy.
	mask, err := strconv.ParseUint(podman.CurrentUmask(), 8, 32)
	if err != nil {
		return fmt.Errorf("read mirror copy umask: %w", err)
	}
	// Publish chmods its input explicitly, so apply the host mask ourselves
	// rather than widening permissions selected by a restrictive caller.
	publish := mirror.publish
	if publish == nil {
		publish = atomicfile.Publish
	}
	if err := publish(destination, output.Name(), 0o644&^fs.FileMode(mask), atomicfile.ReplaceRegular); err != nil {
		return err
	}
	if mirror.move {
		// Publication may take time (including fsync). Recheck the verified
		// source immediately before unlink, not just before copying/publishing.
		if err := mirror.validateCandidate(candidate); err != nil {
			return err
		}
		return os.Remove(source)
	}
	return nil
}

func singleRegular(info os.FileInfo) bool {
	status, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && status.Nlink == 1
}

func withinPath(candidate, root string) bool {
	relative, err := filepath.Rel(root, candidate)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func fileIdentity(info os.FileInfo) string {
	status, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d:%d:%d", status.Dev, status.Ino, info.Size(), status.Mtim.Sec*1e9+status.Mtim.Nsec, status.Ctim.Sec*1e9+status.Ctim.Nsec)
}

func fileObject(info os.FileInfo) string {
	status, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d:%d", status.Dev, status.Ino, info.Size(), status.Mtim.Sec*1e9+status.Mtim.Nsec)
}

func humanBytes(value int64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	number := float64(value)
	unit := 0
	for number >= 1024 && unit < len(units)-1 {
		number /= 1024
		unit++
	}
	return fmt.Sprintf("%.2f %s", number, units[unit])
}
