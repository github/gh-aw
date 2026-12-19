//go:build !integration

package workflow

import "testing"

func TestContainsCheckout(t *testing.T) {
	tests := []struct {
		name        string
		customSteps string
		expected    bool
	}{
		{
			name:        "empty steps",
			customSteps: "",
			expected:    false,
		},
		{
			name: "contains actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd",
			customSteps: `steps:
  - name: Checkout
    uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd`,
			expected: true,
		},
		{
			name: "contains actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd",
			customSteps: `steps:
  - uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd
    with:
      token: ${{ secrets.GITHUB_TOKEN }}`,
			expected: true,
		},
		{
			name: "contains different action",
			customSteps: `steps:
  - name: Setup Node
    uses: actions/setup-node@395ad3262231945c25e8478fd5baf05154b1d79f
    with:
      node-version: '18'`,
			expected: false,
		},
		{
			name: "mixed steps with checkout",
			customSteps: `steps:
  - name: Checkout repository
    uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd
  - name: Setup Node
    uses: actions/setup-node@395ad3262231945c25e8478fd5baf05154b1d79f`,
			expected: true,
		},
		{
			name: "case insensitive detection",
			customSteps: `steps:
  - name: Checkout
    uses: Actions/Checkout@v5`,
			expected: true,
		},
		{
			name: "checkout in middle of other text",
			customSteps: `steps:
  - name: Custom step
    run: echo "before checkout"
  - uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd
  - name: After checkout
    run: echo "done"`,
			expected: true,
		},
		// Additional extensive edge case tests for ContainsCheckout
		{
			name: "checkout with no version",
			customSteps: `steps:
  - uses: actions/checkout`,
			expected: true,
		},
		{
			name: "checkout with specific commit",
			customSteps: `steps:
  - uses: actions/checkout@8f4b7f84864484a7bf31766abe9204da3cbe65b3`,
			expected: true,
		},
		{
			name: "checkout with branch reference",
			customSteps: `steps:
  - uses: actions/checkout@main`,
			expected: true,
		},
		{
			name: "checkout action in quotes",
			customSteps: `steps:
  - name: Checkout
    uses: "actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd"`,
			expected: true,
		},
		{
			name: "checkout action in single quotes",
			customSteps: `steps:
  - uses: 'actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd'`,
			expected: true,
		},
		{
			name: "checkout with extra whitespace",
			customSteps: `steps:
  - uses:   actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd   `,
			expected: true,
		},
		{
			name: "checkout in multiline YAML",
			customSteps: `steps:
  - name: Checkout
    uses: >
      actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd`,
			expected: true,
		},
		{
			name: "checkout in run command (should not match)",
			customSteps: `steps:
  - name: Echo checkout
    run: echo "actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd"`,
			expected: false,
		},
		{
			name: "checkout in comment (should not match)",
			customSteps: `steps:
  - name: Setup
    uses: actions/setup-node@395ad3262231945c25e8478fd5baf05154b1d79f
    # TODO: add actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd`,
			expected: false,
		},
		{
			name: "similar but not checkout action",
			customSteps: `steps:
  - uses: actions/cache@v3
  - uses: my-actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd`,
			expected: false,
		},
		{
			name: "checkout in different format",
			customSteps: `steps:
  - name: Checkout code
    uses: |
      actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd`,
			expected: true,
		},
		{
			// Malformed YAML: returns false — see findFirstCheckoutStepIndex godoc.
			name: "malformed YAML with checkout",
			customSteps: `steps
  - uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd`,
			expected: false,
		},
		{
			name: "checkout with complex parameters",
			customSteps: `steps:
  - name: Checkout repository
    uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd
    with:
      fetch-depth: 0
      token: ${{ secrets.GITHUB_TOKEN }}
      submodules: recursive`,
			expected: true,
		},
		{
			name: "multiple checkouts",
			customSteps: `steps:
  - uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd
  - name: Setup
    run: echo "setup"
  - uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd
    with:
      path: subdirectory`,
			expected: true,
		},
		{
			name: "checkout with unusual casing",
			customSteps: `steps:
  - uses: ACTIONS/CHECKOUT@V5`,
			expected: true,
		},
		{
			name: "checkout in conditional step",
			customSteps: `steps:
  - if: github.event_name == 'push'
    uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd`,
			expected: true,
		},
		{
			name: "very long steps with checkout buried inside",
			customSteps: `steps:
  - name: Step 1
    run: echo "first"
  - name: Step 2
    run: echo "second"
  - name: Step 3
    run: echo "third"
  - name: Checkout buried
    uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd
  - name: Step 5
    run: echo "fifth"`,
			expected: true,
		},
		// Bare sequence form (no "steps:" wrapper): older call sites pass the
		// step list directly as a YAML sequence.
		{
			name: "bare sequence with unnamed checkout",
			customSteps: `- uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd
  with:
    fetch-depth: 0
    persist-credentials: false`,
			expected: true,
		},
		{
			name: "bare sequence with named checkout",
			customSteps: `- name: Checkout
  uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd`,
			expected: true,
		},
		{
			name: "bare sequence without checkout",
			customSteps: `- name: Setup Node
  uses: actions/setup-node@v4`,
			expected: false,
		},
		// Malformed YAML: findFirstCheckoutStepIndex returns (0, false) rather
		// than attempting substring detection on unparseable input.  Callers
		// that need checkout detection must supply valid YAML.
		{
			name:        "malformed YAML — explicit parse-error path",
			customSteps: `{invalid: [yaml`,
			expected:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ContainsCheckout(tt.customSteps)
			if result != tt.expected {
				t.Errorf("ContainsCheckout() = %v, expected %v", result, tt.expected)
			}
		})
	}
}
