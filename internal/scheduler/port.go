package scheduler

import "fmt"

type Work struct {
	WorkRef         string
	CausalRef       string
	WorldGeneration string
	DelayToken      string
	Run             func()
}

type Port interface {
	BindingRef() string
	ValidateBinding(string) bool
	Schedule(Work) error
	Wait(logicalDuration string, terminal func() bool) (bool, error)
}

type UnsupportedDurationError struct{ Token string }

func (e *UnsupportedDurationError) Error() string {
	return fmt.Sprintf("unsupported logical duration %q", e.Token)
}
