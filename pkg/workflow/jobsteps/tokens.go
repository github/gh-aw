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
	for _, s := range job.steps {
		if s.fields["id"] == "create-token" && s.mint() != "" {
			minted = true
			continue
		}
		if !minted || s.legacy == nil {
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
