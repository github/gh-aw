//go:build !js && !wasm

package workqueue

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// Agent intent collection (`gh aw work-queue step collect-intents`): the agent job copies
// the staged intent files out of the safe-outputs directory as bytes, never
// following links; trusted ingestion validates each intent later.

// collectedIntentFiles are the staged files the agent job copies.
var collectedIntentFiles = []string{controlIntentFile, finishIntentFile}

// intentCollection is the outcome of one staged file.
type intentCollection struct {
	Filename string `json:"filename"`
	Bytes    *int   `json:"bytes,omitempty"`
	Status   string `json:"status"`
}

// copyIntentFile copies one bounded staged intent file without following links.
func copyIntentFile(source, destination string) (int, error) {
	if info, err := os.Lstat(source); err != nil || !info.Mode().IsRegular() {
		return 0, errors.Join(protocol.PlainError("work_queue_collection_source_invalid"), err)
	}
	input, err := openIntentSource(source)
	if err != nil {
		return 0, err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxIntentBytes {
		return 0, errors.Join(protocol.PlainError("work_queue_collection_limit"), err)
	}
	data, err := io.ReadAll(io.LimitReader(input, maxIntentBytes+1))
	if err != nil {
		return 0, err
	}
	nonblank := 0
	for line := range strings.SplitSeq(strings.ToValidUTF8(string(data), "\uFFFD"), "\n") {
		if !protocol.IsBlank(line) {
			nonblank++
		}
	}
	if len(data) > maxIntentBytes || nonblank > maxIntents {
		return 0, protocol.PlainError("work_queue_collection_limit")
	}
	output, err := openIntentDestination(destination)
	if err != nil {
		return 0, err
	}
	defer output.Close()
	outputInfo, err := output.Stat()
	if err != nil || !outputInfo.Mode().IsRegular() || intentFileLinks(outputInfo) != 1 {
		return 0, errors.Join(protocol.PlainError("work_queue_collection_destination_invalid"), err)
	}
	if err := output.Truncate(0); err != nil {
		return 0, err
	}
	if _, err := output.Write(data); err != nil {
		return 0, err
	}
	return len(data), output.Close()
}

// collectIntents copies each present staged file of sourceDir into outputDir.
func collectIntents(runtime *runtime, sourceDir, outputDir string) ([]intentCollection, error) {
	if err := os.MkdirAll(outputDir, constants.DirPermPublic); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(outputDir); err != nil || !info.IsDir() {
		return nil, errors.Join(protocol.PlainError("work_queue_collection_destination_invalid"), err)
	}
	results := []intentCollection{}
	failed := false
	for _, filename := range collectedIntentFiles {
		source := filepath.Join(sourceDir, filename)
		if _, err := os.Stat(source); err != nil {
			continue
		}
		bytes, err := func() (int, error) {
			if info, err := os.Lstat(sourceDir); err != nil || !info.IsDir() {
				return 0, protocol.PlainError("work_queue_collection_source_invalid")
			}
			return copyIntentFile(source, filepath.Join(outputDir, filename))
		}()
		if err != nil {
			results = append(results, intentCollection{Filename: filename, Status: "rejected"})
			runtime.Error("Work queue intent collection rejected " + filename)
			failed = true
			continue
		}
		results = append(results, intentCollection{Filename: filename, Bytes: &bytes, Status: "collected"})
	}
	if failed {
		return results, &ExitError{Code: 1}
	}
	return results, nil
}

// runCollectIntentsStep copies the agent's staged intents from
// ${RUNNER_TEMP}/gh-aw/safeoutputs/work-queue to /tmp/gh-aw.
func runCollectIntentsStep(runtime *runtime) error {
	if runtime.Getenv("RUNNER_TEMP") == "" {
		return protocol.PlainError("work_queue_collection_runner_temp_missing")
	}
	_, err := collectIntents(runtime, stagedIntentPath(runtime.Env, ""), "/tmp/gh-aw")
	return err
}
