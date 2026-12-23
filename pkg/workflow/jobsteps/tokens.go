package jobsteps

import (
	"slices"
	"strings"
)

type TokenPosition struct{ Fragment, Offset int }

type TokenField struct {
	TokenPosition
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
		if s.legacy == nil {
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
			continue
		}
		for i, f := range slices.Backward(s.legacy.fields) {
			if f.token == nil {
				continue
			}
			f.value = f.token.Minted
			if name := f.token.SecretName; name != "" {
				s.legacy.fields = slices.Insert(s.legacy.fields, i+1, envField("SECRET_"+name, f.token.Minted))
				f.value = strings.TrimSuffix(f.token.Fallback, "'") + "," + name + "'"
			}
			f.token = nil
			s.legacy.fields[i] = f
		}
	}
	return minted
}
