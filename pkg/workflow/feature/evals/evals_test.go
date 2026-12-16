//go:build !integration

package evals

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode_Zero_WhenNil(t *testing.T) {
	t.Parallel()
	cfg, err := Decode(nil)
	require.NoError(t, err)
	assert.False(t, cfg.HasEvals())
	assert.Empty(t, cfg.Questions)
	assert.Empty(t, cfg.Model)
	assert.Nil(t, cfg.RunsOn)
}

func TestDecode_ShorthandForm(t *testing.T) {
	t.Parallel()
	cfg, err := Decode([]any{
		map[string]any{"id": "builds", "question": "Does the code compile?"},
		map[string]any{"id": "tests", "question": "Do all tests pass?"},
	})
	require.NoError(t, err)
	assert.True(t, cfg.HasEvals())
	require.Len(t, cfg.Questions, 2)
	assert.Equal(t, Question{ID: "builds", Question: "Does the code compile?"}, cfg.Questions[0])
	assert.Equal(t, Question{ID: "tests", Question: "Do all tests pass?"}, cfg.Questions[1])
	assert.Empty(t, cfg.Model)
	assert.Nil(t, cfg.RunsOn)
}

func TestDecode_ExtendedForm(t *testing.T) {
	t.Parallel()
	cfg, err := Decode(map[string]any{
		"questions": []any{
			map[string]any{"id": "focused", "question": "Is the change focused?"},
		},
		"model":   "  openai/gpt-4o-mini  ",
		"runs-on": "ubuntu-24.04",
	})
	require.NoError(t, err)
	assert.True(t, cfg.HasEvals())
	require.Len(t, cfg.Questions, 1)
	assert.Equal(t, "focused", cfg.Questions[0].ID)
	assert.Equal(t, "openai/gpt-4o-mini", cfg.Model)
	assert.Equal(t, "ubuntu-24.04", cfg.RunsOn)
}

func TestDecode_ExtendedFormRunsOnShapes(t *testing.T) {
	t.Parallel()
	arrayRunsOn := []any{"self-hosted", "linux"}
	cfg, err := Decode(map[string]any{
		"questions": []any{map[string]any{"id": "q1", "question": "OK?"}},
		"runs-on":   arrayRunsOn,
	})
	require.NoError(t, err)
	assert.Equal(t, arrayRunsOn, cfg.RunsOn)

	objectRunsOn := map[string]any{"group": "eval-runners", "labels": []any{"linux"}}
	cfg, err = Decode(map[string]any{
		"questions": []any{map[string]any{"id": "q1", "question": "OK?"}},
		"runs-on":   objectRunsOn,
	})
	require.NoError(t, err)
	assert.Equal(t, objectRunsOn, cfg.RunsOn)
}

func TestDecode_TrimsWhitespace(t *testing.T) {
	t.Parallel()
	cfg, err := Decode([]any{
		map[string]any{"id": "  q1  ", "question": "  Is it OK?  "},
	})
	require.NoError(t, err)
	require.Len(t, cfg.Questions, 1)
	assert.Equal(t, Question{ID: "q1", Question: "Is it OK?"}, cfg.Questions[0])
}

func TestDecode_RejectsInvalidInputs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		section any
		wantErr []string
	}{
		{
			name:    "invalid top-level type",
			section: "invalid",
			wantErr: []string{"evals must be a list of questions or an object"},
		},
		{
			name:    "empty list",
			section: []any{},
			wantErr: []string{"at least one question"},
		},
		{
			name:    "empty object",
			section: map[string]any{},
			wantErr: []string{"at least one question"},
		},
		{
			name:    "wrong type questions",
			section: map[string]any{"questions": "not-a-list"},
			wantErr: []string{"evals.questions", "list"},
		},
		{
			name: "non-string model",
			section: map[string]any{
				"questions": []any{map[string]any{"id": "q1", "question": "Is it correct?"}},
				"model":     42,
			},
			wantErr: []string{"evals.model", "string"},
		},
		{
			name:    "non-object question item",
			section: []any{"not-an-object"},
			wantErr: []string{"evals item 0 must be an object"},
		},
		{
			name:    "missing id",
			section: []any{map[string]any{"question": "Something?"}},
			wantErr: []string{"missing the required 'id' field"},
		},
		{
			name:    "missing question",
			section: []any{map[string]any{"id": "q1"}},
			wantErr: []string{"missing the required 'question' field"},
		},
		{
			name:    "empty id",
			section: []any{map[string]any{"id": "  ", "question": "Something?"}},
			wantErr: []string{"'id' that is not a non-empty string"},
		},
		{
			name:    "empty question",
			section: []any{map[string]any{"id": "q1", "question": "  "}},
			wantErr: []string{"'question' that is not a non-empty string"},
		},
		{
			name: "per-question string model override",
			section: []any{
				map[string]any{"id": "q1", "question": "Is it correct?", "model": "openai/gpt-4o"},
			},
			wantErr: []string{"all questions share one Decisions request", "Set evals.model"},
		},
		{
			name: "per-question non-string model override",
			section: []any{
				map[string]any{"id": "q1", "question": "Is it correct?", "model": 99},
			},
			wantErr: []string{"model", "all questions share one Decisions request"},
		},
		{
			name: "duplicate id",
			section: []any{
				map[string]any{"id": "builds", "question": "Does it compile?"},
				map[string]any{"id": "builds", "question": "Different question"},
			},
			wantErr: []string{"duplicate id", "builds"},
		},
		{
			name:    "reserved routing_quality id",
			section: []any{map[string]any{"id": "routing_quality", "question": "Did it build?"}},
			wantErr: []string{"reserved for adaptive routing's built-in judge"},
		},
		{
			name:    "reserved routing_environment id",
			section: []any{map[string]any{"id": "routing_environment", "question": "Did it build?"}},
			wantErr: []string{"reserved for adaptive routing's built-in judge"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Decode(tt.section)
			require.Error(t, err)
			for _, sub := range tt.wantErr {
				assert.ErrorContains(t, err, sub)
			}
		})
	}
}

func TestValidate_QuestionLimitAndEmptyQuestion(t *testing.T) {
	t.Parallel()
	cfg := Config{}
	for i := range MaxQuestions {
		cfg.Questions = append(cfg.Questions, Question{ID: strconv.Itoa(i), Question: "Did it succeed?"})
	}
	require.NoError(t, cfg.Validate())

	cfg.Questions = append(cfg.Questions, Question{ID: "overflow", Question: "Did it succeed?"})
	require.ErrorContains(t, cfg.Validate(), "at most 400")

	blank := Config{Questions: []Question{{ID: "q1", Question: "  "}}}
	require.ErrorContains(t, blank.Validate(), "non-empty")
}

func TestConfig_QueryMethods(t *testing.T) {
	t.Parallel()
	var empty Config
	assert.False(t, empty.HasEvals())
	assert.False(t, empty.HasQuestion("builds"))
	assert.Empty(t, empty.FindQuestion("builds"))

	cfg := Config{Questions: []Question{
		{ID: "builds", Question: "Does it build?"},
		{ID: "tests", Question: "Do tests pass?"},
	}}
	assert.True(t, cfg.HasEvals())
	assert.True(t, cfg.HasQuestion("builds"))
	assert.False(t, cfg.HasQuestion("missing"))
	assert.Equal(t, "Does it build?", cfg.FindQuestion("builds"))
	assert.Empty(t, cfg.FindQuestion("missing"))
}
