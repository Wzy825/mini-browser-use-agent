package evaluation

import (
	"fmt"
	"os"
	"strings"
)

type ArtifactKind string

const (
	ArtifactScreenshot ArtifactKind = "screenshot"
	ArtifactDownload   ArtifactKind = "download"
)

type ArtifactInput struct {
	RunID     string
	SessionID string
	Kind      ArtifactKind
	Path      string
	StepNo    int // 0 表示来源未提供步号。
}

type Artifact struct {
	ID string
	ArtifactInput
}

// ArtifactStore 在内存中登记产物，供本地样例顺序调用。
type ArtifactStore struct {
	artifacts []Artifact
}

func (s *ArtifactStore) Register(input ArtifactInput) (string, error) {
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.SessionID) == "" {
		return "", fmt.Errorf("run ID and session ID are required")
	}
	if input.Kind != ArtifactScreenshot && input.Kind != ArtifactDownload {
		return "", fmt.Errorf("unsupported artifact kind %q", input.Kind)
	}
	if input.StepNo < 0 {
		return "", fmt.Errorf("invalid step number %d", input.StepNo)
	}

	file, err := os.Open(input.Path)
	if err != nil {
		return "", fmt.Errorf("open artifact: %w", err)
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if statErr != nil {
		return "", fmt.Errorf("stat artifact: %w", statErr)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("artifact must be a regular file")
	}
	if closeErr != nil {
		return "", fmt.Errorf("close artifact: %w", closeErr)
	}

	id := fmt.Sprintf("artifact_%d", len(s.artifacts)+1)
	s.artifacts = append(s.artifacts, Artifact{ID: id, ArtifactInput: input})
	return id, nil
}

func (s *ArtifactStore) ByRun(runID string) []Artifact {
	result := make([]Artifact, 0)
	for _, artifact := range s.artifacts {
		if artifact.RunID == runID {
			result = append(result, artifact)
		}
	}
	return result
}
