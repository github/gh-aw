//go:build !integration

package workflow

import "testing"

func TestCompiler_SetFileTracker_Simple(t *testing.T) {
	// Create compiler
	compiler := NewCompiler()

	// Initial state should have nil tracker
	if compiler.fileTracker != nil {
		t.Errorf("Expected initial fileTracker to be nil")
	}

	// Create mock tracker
	mockTracker := &SimpleMockFileTracker{}

	// Set tracker
	compiler.SetFileTracker(mockTracker)

	// Verify tracker was set
	if compiler.fileTracker != mockTracker {
		t.Errorf("Expected tracker to be set")
	}

	// Set to nil
	compiler.SetFileTracker(nil)

	// Verify tracker is nil
	if compiler.fileTracker != nil {
		t.Errorf("Expected tracker to be nil after setting to nil")
	}
}

// SimpleMockFileTracker is a basic implementation for testing
type SimpleMockFileTracker struct {
	tracked []string
}

func (s *SimpleMockFileTracker) TrackCreated(filePath string) {
	s.tracked = append(s.tracked, filePath)
}
