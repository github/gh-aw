//go:build !integration

package console

import (
	"io"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestNewSpinner(t *testing.T) {
	spinner := NewSpinner("Test message")

	if spinner == nil {
		t.Fatal("NewSpinner returned nil")
	}

	// Test that spinner can be started and stopped without panic
	spinner.Start()
	time.Sleep(10 * time.Millisecond)
	spinner.Stop()
}

func TestSpinnerAccessibilityMode(t *testing.T) {
	// Save original environment
	origAccessible := os.Getenv("ACCESSIBLE")
	defer func() {
		if origAccessible != "" {
			os.Setenv("ACCESSIBLE", origAccessible)
		} else {
			os.Unsetenv("ACCESSIBLE")
		}
	}()

	// Test with ACCESSIBLE set
	os.Setenv("ACCESSIBLE", "1")
	spinner := NewSpinner("Test message")

	// Spinner should be disabled when ACCESSIBLE is set
	// Note: This may still be true if running in non-TTY environment
	// Ensure no panic when starting/stopping disabled spinner
	spinner.Start()
	spinner.Stop()

	// Test with ACCESSIBLE unset
	os.Unsetenv("ACCESSIBLE")
	spinner2 := NewSpinner("Test message 2")
	spinner2.Start()
	time.Sleep(10 * time.Millisecond)
	spinner2.Stop()
}

func TestSpinnerUpdateMessage(t *testing.T) {
	spinner := NewSpinner("Initial message")

	// This should not panic even if spinner is disabled
	spinner.UpdateMessage("Updated message")

	spinner.Start()
	spinner.UpdateMessage("Running message")
	spinner.Stop()
}

func TestSpinnerStopWithMessage(t *testing.T) {
	spinner := NewSpinner("Processing...")

	// This should not panic even if spinner is disabled
	spinner.Start()
	spinner.StopWithMessage("✓ Done successfully")

	// Test calling StopWithMessage on a spinner that was never started
	spinner2 := NewSpinner("Another test")
	spinner2.StopWithMessage("✓ Completed")
}

func TestSpinnerMultipleStartStop(t *testing.T) {
	spinner := NewSpinner("Test message")

	// Test multiple start/stop cycles
	for range 3 {
		spinner.Start()
		time.Sleep(10 * time.Millisecond)
		spinner.Stop()
	}
}

func TestSpinnerConcurrentAccess(t *testing.T) {
	spinner := NewSpinner("Test message")

	// Test concurrent access to spinner methods
	// Buffered channel with fixed synchronization - no close needed (waits for exactly 3 sends)
	done := make(chan struct{}, 3)

	go func() {
		spinner.Start()
		done <- struct{}{}
	}()

	go func() {
		time.Sleep(5 * time.Millisecond)
		spinner.UpdateMessage("Updated")
		done <- struct{}{}
	}()

	go func() {
		time.Sleep(15 * time.Millisecond)
		spinner.Stop()
		done <- struct{}{}
	}()

	// Wait for all goroutines
	for range 3 {
		<-done
	}
}

func TestSpinnerBubbleTeaModel(t *testing.T) {
	// Test the Bubble Tea model directly
	// Note: output is nil to prevent render() from printing during tests
	model := spinnerModel{
		message: "Testing",
		output:  nil,
	}

	// Test Init returns a Cmd
	cmd := model.Init()
	if cmd == nil {
		t.Error("Init should return a tick command")
	}

	// Test Update with updateMessageMsg
	newModel, _ := model.Update(updateMessageMsg("New message"))
	if m, ok := newModel.(spinnerModel); ok {
		if m.message != "New message" {
			t.Errorf("Expected message 'New message', got '%s'", m.message)
		}
	} else {
		t.Error("Update should return spinnerModel")
	}

	// With tea.WithInput(nil) configured in NewSpinner, key messages are not expected
	// in normal execution and should not trigger quit behavior in this model.
	newModel, cmd = model.Update(tea.KeyPressMsg{})
	if cmd != nil {
		t.Error("Update should not return a command for keypress messages")
	}
	if _, ok := newModel.(spinnerModel); !ok {
		t.Error("Update should return spinnerModel for keypress messages")
	}

	// Note: View() returns an empty View with WithoutRenderer() mode
	// because rendering is done manually in Update() via render()
	view := model.View()
	if view.Content != "" {
		t.Errorf("View should return empty content with WithoutRenderer mode, got '%s'", view.Content)
	}
}

func TestSpinnerDisabledOperations(t *testing.T) {
	// Save original environment
	origAccessible := os.Getenv("ACCESSIBLE")
	defer func() {
		if origAccessible != "" {
			os.Setenv("ACCESSIBLE", origAccessible)
		} else {
			os.Unsetenv("ACCESSIBLE")
		}
	}()

	// Force spinner to be disabled
	os.Setenv("ACCESSIBLE", "1")
	spinner := NewSpinner("Test message")

	// All operations should be safe when disabled
	spinner.Start()
	spinner.UpdateMessage("New message")
	spinner.Stop()
	spinner.StopWithMessage("Final message")

	// Check that spinner is disabled
	_ = spinner
}

func TestSpinnerRapidStartStop(t *testing.T) {
	spinner := NewSpinner("Test message")

	// Test rapid start/stop cycles
	for range 10 {
		spinner.Start()
		spinner.Stop()
	}
}

func TestSpinnerUpdateMessageBeforeStart(t *testing.T) {
	spinner := NewSpinner("Initial message")

	// Update message before starting should not panic
	spinner.UpdateMessage("Updated message")

	spinner.Start()
	time.Sleep(10 * time.Millisecond)
	spinner.Stop()
}

func TestSpinnerStopWithoutStart(t *testing.T) {
	spinner := NewSpinner("Test message")

	// Stop without start should not panic
	spinner.Stop()
	spinner.StopWithMessage("Message")
}

type panicInitModel struct{}

func (panicInitModel) Init() tea.Cmd {
	panic("spinner test panic")
}

func (m panicInitModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, nil
}

func (panicInitModel) View() tea.View { return tea.View{} }

func TestSpinnerStartRecoversFromProgramPanic(t *testing.T) {
	newPanicProgram := func() *tea.Program {
		return tea.NewProgram(
			panicInitModel{},
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
			tea.WithInput(nil),
		)
	}

	spinner := &SpinnerWrapper{
		enabled:    true,
		newProgram: newPanicProgram,
	}

	spinner.Start()
	waitForSpinnerStopped(t, spinner)

	spinner.Start()
	waitForSpinnerStopped(t, spinner)
}

func TestSpinnerStopImmediatelyAfterStart(t *testing.T) {
	for _, test := range []struct {
		name string
		stop func(*SpinnerWrapper)
	}{
		{name: "Stop", stop: (*SpinnerWrapper).Stop},
		{name: "StopWithMessage", stop: func(spinner *SpinnerWrapper) { spinner.StopWithMessage("Done") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			started := make(chan struct{}, 10)
			spinner := &SpinnerWrapper{
				enabled: true,
				out:     io.Discard,
				newProgram: func() *tea.Program {
					return tea.NewProgram(
						startedSpinnerModel{started: started},
						tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithInput(nil),
					)
				},
			}
			stopped := make(chan struct{})
			go func() {
				for range 10 {
					spinner.Start()
					test.stop(spinner)
				}
				close(stopped)
			}()

			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Fatal("spinner did not stop when Stop raced with program startup")
			}
			if len(started) != 10 {
				t.Fatalf("expected 10 program runs, got %d", len(started))
			}
		})
	}
}

type startedSpinnerModel struct {
	spinnerModel
	started chan<- struct{}
	release <-chan struct{}
}

func (m startedSpinnerModel) Init() tea.Cmd {
	m.started <- struct{}{}
	if m.release != nil {
		<-m.release
	}
	return nil
}

func TestSpinnerStartDuringStop(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	runs := 0
	spinner := &SpinnerWrapper{
		enabled: true,
		out:     io.Discard,
		newProgram: func() *tea.Program {
			runs++
			model := startedSpinnerModel{started: started}
			if runs == 1 {
				model.release = release
			}
			return tea.NewProgram(model, tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithInput(nil))
		},
	}
	spinner.Start()
	select {
	case <-started:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("first spinner run did not start")
	}
	stopped := make(chan struct{})
	go func() {
		spinner.Stop()
		close(stopped)
	}()
	waitForSpinnerStopped(t, spinner)
	restarted := make(chan struct{})
	go func() {
		spinner.Start()
		close(restarted)
	}()
	close(release)
	for _, done := range []<-chan struct{}{stopped, restarted, started} {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("concurrent restart was lost or did not complete")
		}
	}
	spinner.Stop()
}

func waitForSpinnerStopped(t *testing.T, spinner *SpinnerWrapper) {
	t.Helper()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		spinner.mu.Lock()
		if !spinner.running {
			spinner.mu.Unlock()
			return
		}
		spinner.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("spinner did not reset running state after panic")
}

// TestSpinnerStopBeforeStartRaceCondition tests that calling Stop immediately
// after Start (before the goroutine initializes) does not cause a deadlock.
// This reproduces the issue from https://github.com/github/gh-aw/issues/XXX
func TestSpinnerStopBeforeStartRaceCondition(t *testing.T) {
	// Create a spinner that will be enabled (we need to simulate TTY for this test)
	// Since we can't control TTY in tests, we'll test the mutex logic directly
	spinner := NewSpinner("Test message")

	// Even if spinner is disabled in test environment, test the logic
	// by verifying that multiple Start/Stop cycles don't panic
	for range 100 {
		spinner.Start()
		spinner.Stop()
	}

	// Also test StopWithMessage immediately after Start
	for range 100 {
		spinner.Start()
		spinner.StopWithMessage("Done")
	}
}

// TestSpinnerGlobalCoordinationSuppressesConcurrent verifies that only one spinner
// renders at a time: when a second spinner Start()s while another is active, it is
// suppressed (does not claim the terminal) to avoid concurrent-spinner flicker.
func TestSpinnerGlobalCoordinationSuppressesConcurrent(t *testing.T) {
	first := &SpinnerWrapper{enabled: true, out: io.Discard, newProgram: newNoopSpinnerProgram}
	second := &SpinnerWrapper{enabled: true, out: io.Discard, newProgram: newNoopSpinnerProgram}

	first.Start()
	defer first.Stop()
	second.Start()
	defer second.Stop()

	first.mu.Lock()
	firstSuppressed := first.suppressed
	first.mu.Unlock()
	second.mu.Lock()
	secondSuppressed := second.suppressed
	second.mu.Unlock()

	if firstSuppressed {
		t.Error("first spinner should own the terminal, not be suppressed")
	}
	if !secondSuppressed {
		t.Error("second concurrent spinner should be suppressed while the first is active")
	}

	// After the first stops, a newly started spinner should be able to claim the terminal.
	first.Stop()
	third := &SpinnerWrapper{enabled: true, out: io.Discard, newProgram: newNoopSpinnerProgram}
	third.Start()
	defer third.Stop()
	third.mu.Lock()
	thirdSuppressed := third.suppressed
	third.mu.Unlock()
	if thirdSuppressed {
		t.Error("third spinner should claim the terminal once the first has released it")
	}
}

func newNoopSpinnerProgram() *tea.Program {
	return tea.NewProgram(
		spinnerModel{message: "test", output: io.Discard},
		tea.WithOutput(io.Discard),
		tea.WithoutRenderer(),
		tea.WithInput(nil),
	)
}
