package config

import "testing"

func TestCheckSourceOnDarwin(t *testing.T) {
	for _, s := range []SecretSource{{Ref: "keychain:x"}, {}, {Ref: "env:X"}} {
		if err := CheckSource("X", s); err != nil {
			t.Errorf("CheckSource(%q) = %v; want nil", s.Ref, err)
		}
	}
}
