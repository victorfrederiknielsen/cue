package config

import (
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func TestCheckJobSecrets(t *testing.T) {
	j := &job.Job{Policy: job.Policy{Env: []string{"GH_TOKEN"}}, Gate: &job.Gate{Env: []string{"OTHER"}}}
	secrets := map[string]SecretSource{
		"GH_TOKEN": {Ref: "env:GH_TOKEN"},
		"OTHER":    {Command: []string{"true"}},
	}
	if errs := CheckJobSecrets(j, secrets); len(errs) != 0 {
		t.Errorf("good sources: errors = %v", errs)
	}
	if errs := CheckJobSecrets(&job.Job{}, nil); len(errs) != 0 {
		t.Errorf("no name: errors = %v", errs)
	}
}
