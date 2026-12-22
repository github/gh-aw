package jobsteps

import (
	"fmt"
	"slices"
	"strings"
)

type TokenPosition struct{ Fragment, Offset int }

type TokenField struct {
	TokenPosition
	Fallback, Minted string
	SecretName       string
}

func (job *List) attachToken(token TokenField, offsets, starts []int) error {
	if token.Fragment < 0 || token.Fragment >= len(offsets)-1 {
		return fmt.Errorf("missing token fragment %d", token.Fragment)
	}
	at := offsets[token.Fragment] + token.Offset
	i, _ := slices.BinarySearch(starts, at+1)
	if i > 0 && i <= job.Len() {
		pos := starts[i-1]
		if i == 1 {
			pos = 0
		}
		for j := range job.steps[i-1].legacy.fields {
			f := &job.steps[i-1].legacy.fields[j]
			pos += len(f.prefix)
			if f.env && pos == at && f.value == token.Fallback {
				f.token = &token
				return nil
			}
			pos += len(f.value) + len(f.suffix)
		}
	}
	return fmt.Errorf("expected default token field %q in fragment %d at offset %d", token.Fallback, token.Fragment, token.Offset)
}

func (s step) mint() string {
	uses, _ := s.fields["uses"].(string)
	if strings.HasPrefix(uses, "actions/create-github-app-token@") {
		return uses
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
