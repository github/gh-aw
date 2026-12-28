package jobsteps

import (
	"slices"
	"strings"
)

type TokenField struct {
	Fallback, Minted string
	SecretName       string
}

func (s step) mint() string {
	uses, _ := s.fields["uses"].(string)
	if strings.HasPrefix(uses, "actions/create-github-app-token@") {
		ref, _, _ := strings.Cut(uses, " #")
		return ref
	}
	return ""
}

func (job *List) HasFederatedMint(refs []string) bool {
	for _, s := range job.steps {
		if ref := s.mint(); ref == "" || !slices.Contains(refs, ref) {
			continue
		}
		with, _ := s.fields["with"].(map[string]any)
		_, client := with["client-id"]
		_, private := with["private-key"]
		_, skip := with["skip-token-revoke"]
		if client && !private && skip {
			return true
		}
	}
	return false
}

func (job *List) BindTokens() bool {
	minted := false
	for i := range job.steps {
		s := &job.steps[i]
		if s.fields["id"] == "create-token" && s.mint() != "" {
			minted = true
			continue
		}
		if !minted {
			continue
		}

		env, _ := s.fields["env"].(map[string]any)
		for key, token := range s.tokens {
			if token.SecretName != "" {
				env[key] = token.Fallback + "," + token.SecretName
				env["SECRET_"+token.SecretName] = token.Minted
			} else {
				env[key] = token.Minted
			}
		}
		s.tokens = nil
	}
	return minted
}
