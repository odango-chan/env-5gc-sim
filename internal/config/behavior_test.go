package config

import "testing"

func TestBehaviorFixtureValidation(t *testing.T) {
	valid := &BehaviorSpec{IndeterminateFacts: []string{"UE_REGISTRATION", "VIRTUAL_GROUP"}}
	if err := valid.validate(); err != nil {
		t.Fatalf("valid fixture rejected: %v", err)
	}
	for name, spec := range map[string]*BehaviorSpec{
		"unknown semantic": {IndeterminateFacts: []string{"NOT_A_SEMANTIC"}},
		"duplicate":        {IndeterminateFacts: []string{"UE_REGISTRATION", "UE_REGISTRATION"}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := spec.validate(); err == nil {
				t.Fatal("invalid behavior fixture must fail closed")
			}
		})
	}
}
