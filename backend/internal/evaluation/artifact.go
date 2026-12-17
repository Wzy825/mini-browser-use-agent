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
	RunID     string       `json:"run_id"`
	SessionID string       `json:"session_id"`
	Kind      ArtifactKind `json:"kind"`
	Path      string       `json:"-"`
	StepNo    int          `json:"step_no,omitempty"` // 0 表示来源未提供步号。
}

type Artifact struct {
	ID        string `json:"artifact_id"`
	SourceRef string `json:"source_ref,omitempty"`
	ArtifactInput
}

// ArtifactStore 在内存中登记产物，供本地样例顺序调用。
type ArtifactStore struct {
	artifacts []Artifact
}

func (s *ArtifactStore) Register(input ArtifactInput) (string, error) {
	if err := validateArtifact(input); err != nil {
		return "", err
	}
	id := fmt.Sprintf("artifact_%d", len(s.artifacts)+1)
	s.artifacts = append(s.artifacts, Artifact{ID: id, ArtifactInput: input})
	return id, nil
}

func validateArtifact(input ArtifactInput) error {
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.SessionID) == "" {
		return fmt.Errorf("run ID and session ID are required")
	}
	if input.Kind != ArtifactScreenshot && input.Kind != ArtifactDownload {
		return fmt.Errorf("unsupported artifact kind %q", input.Kind)
	}
	if input.StepNo < 0 {
		return fmt.Errorf("invalid step number %d", input.StepNo)
	}

	file, err := os.Open(input.Path)
	if err != nil {
		return fmt.Errorf("open artifact: %w", err)
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if statErr != nil {
		return fmt.Errorf("stat artifact: %w", statErr)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("artifact must be a regular file")
	}
	if closeErr != nil {
		return fmt.Errorf("close artifact: %w", closeErr)
	}
	return nil
}

func (s *ArtifactStore) ByRun(runID string) []Artifact {
	return ArtifactsForRun(s.artifacts, runID)
}

// ArtifactsForRun 从产物元数据快照中选出同一次运行的记录。
func ArtifactsForRun(artifacts []Artifact, runID string) []Artifact {
	result := make([]Artifact, 0)
	for _, artifact := range artifacts {
		if artifact.RunID == runID {
			result = append(result, artifact)
		}
	}
	return result
}
