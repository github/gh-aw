package main

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunCompileWithRecoverySuccess(t *testing.T) {
	t.Parallel()
	var resolved any
	var rejected error

	runCompileWithRecovery(
		func() (any, error) { return "ok", nil },
		func(result any) { resolved = result },
		func(err error) { rejected = err },
	)

	require.NoError(t, rejected, "successful compilation should not be rejected")
	assert.Equal(t, "ok", resolved, "successful compilation should resolve its result")
}

func TestRunCompileWithRecoveryError(t *testing.T) {
	t.Parallel()
	want := errors.New("compile failed")
	var resolved any
	var rejected error

	runCompileWithRecovery(
		func() (any, error) { return "partial result", want },
		func(result any) { resolved = result },
		func(err error) { rejected = err },
	)

	assert.Nil(t, resolved, "failed compilation should not resolve a result")
	assert.ErrorIs(t, rejected, want, "failed compilation should reject with the compile error")
}

func TestRunCompileWithRecoveryPanic(t *testing.T) {
	t.Parallel()
	var resolved any
	var rejected error

	runCompileWithRecovery(
		func() (any, error) {
			panic("boom")
		},
		func(result any) { resolved = result },
		func(err error) { rejected = err },
	)

	assert.Nil(t, resolved, "panicking compilation should not resolve a result")
	require.Error(t, rejected, "panic should be converted to a rejection")
	require.ErrorContains(t, rejected, "compileWorkflow panic: boom", "panic rejection should include the panic message")
	assert.ErrorContains(t, rejected, "TestRunCompileWithRecoveryPanic", "panic rejection should include the stack trace")
}
