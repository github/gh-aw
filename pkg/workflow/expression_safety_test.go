//go:build !integration

package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

func TestGatewayEventsWrapperSafety(t *testing.T) {
	tests := []struct {
		name        string
		expression  string
		validSyntax bool
		allowed     bool
	}{
		{
			name:        "single_toJSON",
			expression:  "toJSON(gateway.events.foo)",
			validSyntax: true,
			allowed:     true,
		},
		{
			name:        "double_toJSON",
			expression:  "toJSON(toJSON(gateway.events.foo))",
			validSyntax: true,
		},
		{
			name:        "known_non_toJSON_wrapper",
			expression:  "format('{0}', gateway.events.foo)",
			validSyntax: true,
		},
		{
			name:       "unknown_wrapper",
			expression: "someOtherFunc(gateway.events.foo)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, syntaxErr := actionslanguageservice.ParseSyntax(tt.expression)
			if (syntaxErr == nil) != tt.validSyntax {
				t.Fatalf("ParseSyntax() error = %v, want valid syntax %v", syntaxErr, tt.validSyntax)
			}
			if got := isGatewayEventsExpression(tt.expression); got != tt.allowed {
				t.Errorf("isGatewayEventsExpression() = %v, want %v", got, tt.allowed)
			}
			err := validateExpressionSafety("${{ " + tt.expression + " }}")
			if tt.allowed {
				if err != nil {
					t.Fatalf("Expected allowed expression, got: %v", err)
				}
			} else if err == nil {
				t.Fatal("Expected wrapper to be rejected")
			} else if !strings.Contains(err.Error(), tt.expression) {
				t.Errorf("Expected error to contain rejected expression %q, got: %v", tt.expression, err)
			}
		})
	}
}

func TestValidateExpressionSafetyLineTerminators(t *testing.T) {
	tests := []struct {
		name       string
		expression string
		escaped    string
	}{
		{"lf", "github.actor\n", `github.actor\n`},
		{"cr", "github.actor\r", `github.actor\r`},
		{"crlf", "github.actor\r\n", `github.actor\r\n`},
		{"line_separator", "github.actor\u2028", `github.actor\u2028`},
		{"paragraph_separator", "github.actor\u2029", `github.actor\u2029`},
		{"leading", "\ngithub.actor", `\ngithub.actor`},
		{"internal", "github.actor ==\r 'x'", `github.actor ==\r 'x'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, validate := range []func(string) error{validateExpressionSafety, validateRuntimeImportExpressionSafety} {
				err := validate("${{ " + tt.expression + " }}")
				if err == nil {
					t.Fatal("expected a line-break error")
				}
				if !strings.Contains(err.Error(), "expressions must not contain line breaks:") ||
					!strings.Contains(err.Error(), "1 invalid expressions found") ||
					strings.Contains(err.Error(), "unauthorized expressions found") ||
					!strings.Contains(err.Error(), tt.escaped) ||
					strings.Contains(err.Error(), "expressions are not in the allowed list:") ||
					strings.ContainsAny(err.Error(), "\r\u2028\u2029") {
					t.Errorf("unexpected diagnostic: %q", err)
				}
			}
		})
	}

	for _, content := range []string{"${{ github.actor }}", "${{ github.actor == 'x' }}", "text\n${{ github.actor }}"} {
		if err := validateExpressionSafety(content); err != nil {
			t.Errorf("single-line expression %q rejected: %v", content, err)
		}
	}
	err := validateExpressionSafety("${{ github.actor\n}} ${{ secrets.TOKEN }}")
	if err == nil || !strings.Contains(err.Error(), "2 invalid expressions found") ||
		strings.Contains(err.Error(), "unauthorized expressions found") ||
		!strings.Contains(err.Error(), "expressions must not contain line breaks:") ||
		!strings.Contains(err.Error(), `github.actor\n`) ||
		!strings.Contains(err.Error(), "expressions are not in the allowed list:") ||
		!strings.Contains(err.Error(), "secrets.TOKEN") {
		t.Errorf("expected separate diagnostic sections, got: %v", err)
	}
}

func TestValidateExpressionSafety(t *testing.T) {
	tests := []struct {
		name           string
		content        string
		expectError    bool
		expectedErrors []string
	}{
		{
			name:        "no_expressions",
			content:     "This is a simple markdown with no expressions",
			expectError: false,
		},
		{
			name:        "allowed_github_workflow",
			content:     "The workflow name is ${{ github.workflow }}",
			expectError: false,
		},
		{
			name:        "allowed_github_repository",
			content:     "Repository: ${{ github.repository }}",
			expectError: false,
		},
		{
			name:        "allowed_github_run_id",
			content:     "Run ID: ${{ github.run_id }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_issue_number",
			content:     "Issue number: ${{ github.event.issue.number }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_discussion_number",
			content:     "Discussion number: ${{ github.event.discussion.number }}",
			expectError: false,
		},
		{
			name:        "allowed_webhook_batch_context",
			content:     "Items: ${{ toJSON(github.aw.context.items) }}, event: ${{ github.aw.context.webhook.event }}",
			expectError: false,
		},
		{
			name:           "webhook_payloads_are_not_implicitly_allowlisted",
			content:        "${{ toJSON(github.aw.context.webhook) }} ${{ github.aw.context.webhook.deliveries[0].payload }}",
			expectError:    true,
			expectedErrors: []string{"toJSON(github.aw.context.webhook)", "github.aw.context.webhook.deliveries[0].payload"},
		},
		{
			name:        "allowed_gateway_event_accessors",
			content:     "${{ gateway.events }} ${{ toJSON(gateway.events) }} ${{ gateway.events[0].payload.url }} ${{ toJSON(gateway.events.*.payload.type) }} ${{ gateway.events[0].payload.filters['closed-states'][0] }}",
			expectError: false,
		},
		{
			name:           "gateway_access_does_not_allow_arbitrary_context_or_functions",
			content:        "${{ gateway.actor }} ${{ gateway.events[inputs.index] }} ${{ gateway.events[0].payload.url.toString() }} ${{ gateway.events || secrets.TOKEN }}",
			expectError:    true,
			expectedErrors: []string{"gateway.actor", "gateway.events[inputs.index]", "gateway.events[0].payload.url.toString()", "secrets.TOKEN"},
		},
		{
			name:        "gateway_access_rejects_prototype_properties",
			content:     "${{ gateway.events[0].payload['constructor'] }}",
			expectError: true,
		},
		{
			name:        "allowed_needs_task_outputs_text",
			content:     "Task output: ${{ steps.sanitized.outputs.text }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_inputs",
			content:     "User input: ${{ github.event.inputs.name }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_inputs_underscore",
			content:     "Branch input: ${{ github.event.inputs.target_branch }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_inputs_hyphen",
			content:     "Deploy input: ${{ github.event.inputs.deploy-environment }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_workflow_run_name",
			content:     "Workflow: ${{ github.event.workflow_run.name }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_workflow_run_conclusion",
			content:     "Workflow conclusion: ${{ github.event.workflow_run.conclusion }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_workflow_run_html_url",
			content:     "Run URL: ${{ github.event.workflow_run.html_url }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_workflow_run_head_sha",
			content:     "Head SHA: ${{ github.event.workflow_run.head_sha }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_workflow_run_run_number",
			content:     "Run number: ${{ github.event.workflow_run.run_number }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_workflow_run_event",
			content:     "Triggering event: ${{ github.event.workflow_run.event }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_workflow_run_status",
			content:     "Run status: ${{ github.event.workflow_run.status }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_repository_default_branch",
			content:     "Default branch: ${{ github.event.repository.default_branch }}",
			expectError: false,
		},
		{
			name:        "allowed_github_event_name",
			content:     "Event: ${{ github.event_name }}",
			expectError: false,
		},
		{
			name:        "multiple_allowed_expressions",
			content:     "Workflow: ${{ github.workflow }}, Repository: ${{ github.repository }}, Output: ${{ steps.sanitized.outputs.text }}",
			expectError: false,
		},
		{
			name:           "unauthorized_github_token",
			content:        "Using token: ${{ secrets.GITHUB_TOKEN }}",
			expectError:    true,
			expectedErrors: []string{"secrets.GITHUB_TOKEN"},
		},
		{
			name:        "authorized_github_actor",
			content:     "Actor: ${{ github.actor }}",
			expectError: false,
		},
		{
			name:        "authorized_env_variable",
			content:     "Environment: ${{ env.MY_VAR }}",
			expectError: false,
		},
		{
			name:        "unauthorized_steps_output",
			content:     "Step output: ${{ steps.my-step.outputs.result }}",
			expectError: false,
			// Note: steps outputs are allowed, but this is a test case to ensure it
			expectedErrors: []string{"steps.my-step.outputs.result"},
		},
		{
			name:           "mixed_authorized_and_unauthorized",
			content:        "Valid: ${{ github.workflow }}, Invalid: ${{ secrets.API_KEY }}",
			expectError:    true,
			expectedErrors: []string{"secrets.API_KEY"},
		},
		{
			name:           "multiple_unauthorized_expressions",
			content:        "Token: ${{ secrets.GITHUB_TOKEN }}, Valid: ${{ github.actor }}, Env: ${{ env.TEST }}",
			expectError:    true,
			expectedErrors: []string{"secrets.GITHUB_TOKEN"},
		},
		{
			name:        "expressions_with_whitespace",
			content:     "Spaced: ${{   github.workflow   }}, Normal: ${{github.repository}}",
			expectError: false,
		},
		{
			name:           "expressions_with_unauthorized_whitespace",
			content:        "Invalid spaced: ${{   secrets.TOKEN   }}",
			expectError:    true,
			expectedErrors: []string{"secrets.TOKEN"},
		},
		{
			name:        "expressions_in_code_blocks",
			content:     "Code example: `${{ github.workflow }}` and ```${{ github.repository }}```",
			expectError: false,
		},
		{
			name:           "unauthorized_in_code_blocks",
			content:        "Code example: `${{ secrets.TOKEN }}` should still be caught",
			expectError:    true,
			expectedErrors: []string{"secrets.TOKEN"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateExpressionSafety(tt.content)

			if tt.expectError && err == nil {
				t.Errorf("Expected error but got none")
			}

			if !tt.expectError && err != nil {
				t.Errorf("Expected no error but got: %v", err)
			}

			if tt.expectError && err != nil {
				// Check that all expected unauthorized expressions are mentioned in the error
				errorMsg := err.Error()
				for _, expectedError := range tt.expectedErrors {
					if !strings.Contains(errorMsg, expectedError) {
						t.Errorf("Expected error message to contain '%s', but got: %s", expectedError, errorMsg)
					}
				}
			}
		})
	}
}

func TestValidateExpressionSafetyEdgeCases(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		expectError bool
		description string
	}{
		{
			name:        "empty_expression",
			content:     "Empty: ${{ }}",
			expectError: true,
			description: "Empty expressions should be considered unauthorized",
		},
		{
			name:        "malformed_expression_single_brace",
			content:     "Malformed: ${ github.workflow }",
			expectError: false,
			description: "Malformed expressions (single brace) should be ignored",
		},
		{
			name:        "malformed_expression_no_closing",
			content:     "Malformed: ${{ github.workflow",
			expectError: true,
			description: "Unclosed interpolations must fail validation",
		},
		{
			name:        "nested_expressions",
			content:     "Nested: ${{ ${{ github.workflow }} }}",
			expectError: true,
			description: "Nested expressions should be caught",
		},
		{
			name:        "expression_with_functions",
			content:     "Function: ${{ toJson(github.workflow) }}",
			expectError: true,
			description: "Expressions with functions should be unauthorized unless the base expression is allowed",
		},
		{
			name:        "malformed_comparison_with_trailing_unsafe_content",
			content:     "Bad: ${{ github.actor == 'value' |\x0f secrets.TOKEN }}",
			expectError: true,
			description: "Malformed comparisons must not pass via partial comparison matching",
		},
		{
			name:        "multiline_expression",
			content:     "Multi:\n${{ github.workflow\n}}",
			expectError: true,
			description: "Should NOT handle expressions spanning multiple lines - though this is unusual",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateExpressionSafety(tt.content)

			if tt.expectError && err == nil {
				t.Errorf("Expected error for %s but got none", tt.description)
			}

			if !tt.expectError && err != nil {
				t.Errorf("Expected no error for %s but got: %v", tt.description, err)
			}
		})
	}
}

// TestValidateExpressionSafetyWithParser tests the new parser functionality in expression safety
func TestValidateExpressionSafetyWithParser(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantErr     bool
		errContains string
	}{
		{
			name:    "allowed AND expression",
			content: `${{ github.workflow && github.repository }}`,
			wantErr: false,
		},
		{
			name:    "allowed OR expression",
			content: `${{ github.workflow || github.repository }}`,
			wantErr: false,
		},
		{
			name:    "allowed NOT expression",
			content: `${{ !github.workflow }}`,
			wantErr: false,
		},
		{
			name:    "complex allowed expression with parentheses",
			content: `${{ (github.workflow && github.repository) || github.run_id }}`,
			wantErr: false,
		},
		{
			name:        "mixed allowed and unauthorized",
			content:     `${{ github.workflow && secrets.TOKEN }}`,
			wantErr:     true,
			errContains: "secrets.TOKEN",
		},
		{
			name:        "unauthorized in complex expression",
			content:     `${{ (github.workflow || secrets.TOKEN) && github.repository }}`,
			wantErr:     true,
			errContains: "secrets.TOKEN",
		},
		{
			name:    "nested complex allowed expression",
			content: `${{ ((github.workflow && github.repository) || github.run_id) && github.actor }}`,
			wantErr: false,
		},
		{
			name:        "NOT with unauthorized expression",
			content:     `${{ !secrets.TOKEN }}`,
			wantErr:     true,
			errContains: "secrets.TOKEN",
		},
		{
			name:    "unparseable but allowed literal",
			content: `${{ github.workflow }}`,
			wantErr: false,
		},
		{
			name:        "unparseable and unauthorized literal",
			content:     `${{ secrets.INVALID_TOKEN }}`,
			wantErr:     true,
			errContains: "secrets.INVALID_TOKEN",
		},
		// Default-value patterns: safe_expression || 'literal' (#issue)
		{
			name:    "inputs with string default",
			content: `${{ inputs.devices || 'mobile,tablet,desktop' }}`,
			wantErr: false,
		},
		{
			name:    "inputs with simple string default",
			content: `${{ inputs.docs_dir || 'docs' }}`,
			wantErr: false,
		},
		{
			name:    "inputs with command default",
			content: `${{ inputs.build_command || 'npm run build' }}`,
			wantErr: false,
		},
		{
			name:    "inputs with port default",
			content: `${{ inputs.server_port || '4321' }}`,
			wantErr: false,
		},
		{
			name:    "github.event.inputs with string default",
			content: `${{ github.event.inputs.environment || 'production' }}`,
			wantErr: false,
		},
		{
			name:    "multiple default expressions in one block",
			content: "- **Devices**: ${{ inputs.devices || 'mobile,tablet,desktop' }}\n- **Dir**: ${{ inputs.docs_dir || 'docs' }}",
			wantErr: false,
		},
		{
			name:        "unauthorized left side with string default",
			content:     `${{ secrets.TOKEN || 'fallback' }}`,
			wantErr:     true,
			errContains: "secrets.TOKEN",
		},
		// Additional default-value tests: number and boolean literals
		{
			name:    "inputs with number default",
			content: `${{ inputs.timeout || 30 }}`,
			wantErr: false,
		},
		{
			name:    "inputs with boolean default",
			content: `${{ inputs.debug || false }}`,
			wantErr: false,
		},
		{
			name:    "inputs with true boolean default",
			content: `${{ inputs.enabled || true }}`,
			wantErr: false,
		},
		{
			name:    "github.actor with string fallback",
			content: `${{ github.actor || 'unknown' }}`,
			wantErr: false,
		},
		{
			name:    "steps output with string fallback",
			content: `${{ steps.build.outputs.version || '0.0.0' }}`,
			wantErr: false,
		},
		{
			name:    "needs output with string fallback",
			content: `${{ needs.setup.outputs.environment || 'staging' }}`,
			wantErr: false,
		},
		{
			name:    "double-quoted string default",
			content: `${{ inputs.branch || "main" }}`,
			wantErr: true,
		},
		{
			name:    "serve command with double-quoted default",
			content: `${{ inputs.serve_command || "npm run preview" }}`,
			wantErr: true,
		},
		// Full example from the issue
		{
			name: "full issue example",
			content: `- **Repository**: ${{ github.repository }}
- **Run ID**: ${{ github.run_id }}
- **Triggered by**: @${{ github.actor }}
- **Devices to test**: ${{ inputs.devices || 'mobile,tablet,desktop' }}
- **Docs directory**: ${{ inputs.docs_dir || 'docs' }}
- **Build command**: ${{ inputs.build_command || 'npm run build' }}
- **Serve command**: ${{ inputs.serve_command || 'npm run preview' }}
- **Server port**: ${{ inputs.server_port || '4321' }}
- **Working directory**: ${{ github.workspace }}`,
			wantErr: false,
		},
		// env.* with defaults
		{
			name:    "env variable with string default",
			content: `${{ env.LOG_LEVEL || 'info' }}`,
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateExpressionSafety(tt.content)

			if tt.wantErr {
				if err == nil {
					t.Errorf("validateExpressionSafety() expected error but got none")
					return
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("validateExpressionSafety() error = %v, should contain %v", err, tt.errContains)
				}
			} else {
				if err != nil {
					t.Errorf("validateExpressionSafety() unexpected error: %v", err)
				}
			}
		})
	}
}

func TestUnauthorizedExpressionFuzzyMatchSuggestions(t *testing.T) {
	tests := []struct {
		name                string
		content             string
		expectedExpression  string
		expectedSuggestions []string
	}{
		{
			name:               "typo in github.actor",
			content:            "User: ${{ github.actr }}",
			expectedExpression: "github.actr",
			expectedSuggestions: []string{
				"github.actor",
			},
		},
		{
			name:               "typo in github.event.issue.number",
			content:            "Issue: ${{ github.event.issue.numbre }}",
			expectedExpression: "github.event.issue.numbre",
			expectedSuggestions: []string{
				"github.event.issue.number",
			},
		},
		{
			name:               "typo in github.repository",
			content:            "Repo: ${{ github.repositry }}",
			expectedExpression: "github.repositry",
			expectedSuggestions: []string{
				"github.repository",
			},
		},
		{
			name:               "typo in github.workflow",
			content:            "Workflow: ${{ github.workfow }}",
			expectedExpression: "github.workfow",
			expectedSuggestions: []string{
				"github.workflow",
			},
		},
		{
			name:               "typo in github.run_id",
			content:            "Run: ${{ github.run_di }}",
			expectedExpression: "github.run_di",
			expectedSuggestions: []string{
				"github.run_id",
			},
		},
		{
			name:                "no close match for secrets",
			content:             "Secret: ${{ secrets.TOKEN }}",
			expectedExpression:  "secrets.TOKEN",
			expectedSuggestions: []string{}, // No close match expected
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateExpressionSafety(tt.content)

			if err == nil {
				t.Fatal("Expected error for unauthorized expression")
			}

			errMsg := err.Error()

			// Verify the unauthorized expression is in the error message
			if !strings.Contains(errMsg, tt.expectedExpression) {
				t.Errorf("Error message should contain unauthorized expression '%s', got: %s",
					tt.expectedExpression, errMsg)
			}

			// Verify fuzzy match suggestions are present (if expected)
			for _, suggestion := range tt.expectedSuggestions {
				if !strings.Contains(errMsg, suggestion) {
					t.Errorf("Error message should contain suggestion '%s', got: %s",
						suggestion, errMsg)
				}
				// Also verify the "did you mean" format
				if !strings.Contains(errMsg, "did you mean:") {
					t.Errorf("Error message should contain 'did you mean:' for suggestions, got: %s",
						errMsg)
				}
			}

			// If no suggestions expected, verify "did you mean" is not present for that expression
			if len(tt.expectedSuggestions) == 0 {
				// Check if the pattern "- <expression> (did you mean:" appears in the error message
				pattern := fmt.Sprintf("- %s (did you mean:", tt.expectedExpression)
				if strings.Contains(errMsg, pattern) {
					t.Errorf("Error message for '%s' should NOT contain 'did you mean:', got: %s",
						tt.expectedExpression, errMsg)
				}
			}
		})
	}
}

// TestValidateExpressionForDangerousProps tests that dangerous JavaScript property names
// are blocked at compile time to prevent prototype pollution attacks (PR #14826)
func TestValidateExpressionForDangerousProps(t *testing.T) {
	tests := []struct {
		name        string
		expression  string
		expectError bool
		errorProp   string // The dangerous property that should be mentioned in error
	}{
		// Test constructor blocking
		{
			name:        "block_constructor_simple",
			expression:  "github.constructor",
			expectError: true,
			errorProp:   "constructor",
		},
		{
			name:        "block_constructor_in_chain",
			expression:  "github.event.constructor",
			expectError: true,
			errorProp:   "constructor",
		},
		{
			name:        "block_constructor_with_inputs",
			expression:  "inputs.constructor",
			expectError: true,
			errorProp:   "constructor",
		},
		{
			name:        "block_constructor_with_needs",
			expression:  "needs.job.constructor",
			expectError: true,
			errorProp:   "constructor",
		},

		// Test __proto__ blocking
		{
			name:        "block_proto_simple",
			expression:  "github.__proto__",
			expectError: true,
			errorProp:   "__proto__",
		},
		{
			name:        "block_proto_in_chain",
			expression:  "github.event.__proto__",
			expectError: true,
			errorProp:   "__proto__",
		},
		{
			name:        "block_proto_with_inputs",
			expression:  "inputs.__proto__",
			expectError: true,
			errorProp:   "__proto__",
		},

		// Test prototype blocking
		{
			name:        "block_prototype_simple",
			expression:  "github.prototype",
			expectError: true,
			errorProp:   "prototype",
		},
		{
			name:        "block_prototype_in_chain",
			expression:  "github.event.prototype",
			expectError: true,
			errorProp:   "prototype",
		},
		{
			name:        "block_prototype_with_inputs",
			expression:  "inputs.prototype",
			expectError: true,
			errorProp:   "prototype",
		},

		// Test __defineGetter__ blocking
		{
			name:        "block_defineGetter",
			expression:  "github.__defineGetter__",
			expectError: true,
			errorProp:   "__defineGetter__",
		},

		// Test __defineSetter__ blocking
		{
			name:        "block_defineSetter",
			expression:  "github.__defineSetter__",
			expectError: true,
			errorProp:   "__defineSetter__",
		},

		// Test __lookupGetter__ blocking
		{
			name:        "block_lookupGetter",
			expression:  "github.__lookupGetter__",
			expectError: true,
			errorProp:   "__lookupGetter__",
		},

		// Test __lookupSetter__ blocking
		{
			name:        "block_lookupSetter",
			expression:  "github.__lookupSetter__",
			expectError: true,
			errorProp:   "__lookupSetter__",
		},

		// Test hasOwnProperty blocking
		{
			name:        "block_hasOwnProperty",
			expression:  "github.hasOwnProperty",
			expectError: true,
			errorProp:   "hasOwnProperty",
		},

		// Test isPrototypeOf blocking
		{
			name:        "block_isPrototypeOf",
			expression:  "github.isPrototypeOf",
			expectError: true,
			errorProp:   "isPrototypeOf",
		},

		// Test propertyIsEnumerable blocking
		{
			name:        "block_propertyIsEnumerable",
			expression:  "github.propertyIsEnumerable",
			expectError: true,
			errorProp:   "propertyIsEnumerable",
		},

		// Test toString blocking
		{
			name:        "block_toString",
			expression:  "github.toString",
			expectError: true,
			errorProp:   "toString",
		},

		// Test valueOf blocking
		{
			name:        "block_valueOf",
			expression:  "github.valueOf",
			expectError: true,
			errorProp:   "valueOf",
		},

		// Test toLocaleString blocking
		{
			name:        "block_toLocaleString",
			expression:  "github.toLocaleString",
			expectError: true,
			errorProp:   "toLocaleString",
		},

		// Test blocking in array access patterns (bracket notation)
		{
			name:        "block_constructor_in_array_access",
			expression:  "github.event.release.assets[0].constructor",
			expectError: true,
			errorProp:   "constructor",
		},
		{
			name:        "block_proto_in_array_access",
			expression:  "github.event.release.assets[0].__proto__",
			expectError: true,
			errorProp:   "__proto__",
		},

		// Test that safe expressions are allowed
		{
			name:        "allow_safe_github_actor",
			expression:  "github.actor",
			expectError: false,
		},
		{
			name:        "allow_safe_github_repository",
			expression:  "github.repository",
			expectError: false,
		},
		{
			name:        "allow_safe_github_event_issue_number",
			expression:  "github.event.issue.number",
			expectError: false,
		},
		{
			name:        "allow_safe_needs_outputs",
			expression:  "needs.job-id.outputs.result",
			expectError: false,
		},
		{
			name:        "allow_safe_steps_outputs",
			expression:  "steps.step-id.outputs.value",
			expectError: false,
		},
		{
			name:        "allow_mcp_scripts",
			expression:  "inputs.repository",
			expectError: false,
		},
		{
			name:        "allow_safe_env",
			expression:  "env.MY_VAR",
			expectError: false,
		},
		{
			name:        "allow_safe_array_access",
			expression:  "github.event.release.assets[0].id",
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateExpressionForDangerousProps(tt.expression)

			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error for expression '%s', but got nil", tt.expression)
					return
				}

				// Verify error message contains the dangerous property name
				errMsg := err.Error()
				if !strings.Contains(errMsg, tt.errorProp) {
					t.Errorf("Error message should mention dangerous property '%s', got: %s",
						tt.errorProp, errMsg)
				}

				// Verify error message mentions the expression
				if !strings.Contains(errMsg, tt.expression) {
					t.Errorf("Error message should mention expression '%s', got: %s",
						tt.expression, errMsg)
				}
			} else {
				if err != nil {
					t.Errorf("Expected no error for safe expression '%s', but got: %v",
						tt.expression, err)
				}
			}
		})
	}
}

// TestValidateExpressionSafetyWithDangerousProps tests that dangerous properties
// are blocked in full workflow markdown content
func TestValidateExpressionSafetyWithDangerousProps(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		expectError bool
		errorProp   string
	}{
		{
			name:        "block_constructor_in_markdown",
			content:     "The value is ${{ github.constructor }}",
			expectError: true,
			errorProp:   "constructor",
		},
		{
			name:        "block_proto_in_markdown",
			content:     "The value is ${{ inputs.__proto__ }}",
			expectError: true,
			errorProp:   "__proto__",
		},
		{
			name:        "block_prototype_in_markdown",
			content:     "The value is ${{ github.event.prototype }}",
			expectError: true,
			errorProp:   "prototype",
		},
		{
			name:        "block_toString_in_markdown",
			content:     "The value is ${{ github.toString }}",
			expectError: true,
			errorProp:   "toString",
		},
		{
			name:        "allow_safe_expressions_in_markdown",
			content:     "Issue number: ${{ github.event.issue.number }}, Actor: ${{ github.actor }}",
			expectError: false,
		},
		{
			name:        "block_multiple_dangerous_props",
			content:     "First: ${{ github.constructor }}, Second: ${{ inputs.__proto__ }}",
			expectError: true,
			errorProp:   "constructor", // Should catch at least one
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateExpressionSafety(tt.content)

			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error for content with dangerous property, but got nil")
					return
				}

				errMsg := err.Error()
				if !strings.Contains(errMsg, tt.errorProp) {
					t.Errorf("Error message should mention dangerous property '%s', got: %s",
						tt.errorProp, errMsg)
				}
			} else {
				if err != nil {
					t.Errorf("Expected no error for safe content, but got: %v", err)
				}
			}
		})
	}
}
