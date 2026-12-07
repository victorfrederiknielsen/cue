package job

import (
	"reflect"
	"testing"
)

func TestSecretNames(t *testing.T) {
	j := &Job{
		Policy:  Policy{Env: []string{"A", "B"}},
		Gate:    &Gate{Env: []string{"B", "C"}},
		Trigger: Trigger{Webhook: &Webhook{Secret: "D"}},
	}
	want := []string{"A", "B", "C", "D"}
	if got := j.SecretNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("SecretNames = %v, want %v", got, want)
	}
	if got := (&Job{}).SecretNames(); len(got) != 0 {
		t.Errorf("SecretNames of an empty job = %v", got)
	}
}
