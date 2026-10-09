package scheduler

import (
	"reflect"
	"testing"
)

func TestLocalOrdersByLogicalTimeThenInsertion(t *testing.T) {
	s := NewLocal("sched-g1", map[string]int{"0": 0, "1": 1, "5s": 5})
	var got []string
	for _, item := range []struct{ ref, delay string }{{"a", "1"}, {"b", "0"}, {"c", "1"}} {
		item := item
		if err := s.Schedule(Work{WorkRef: item.ref, DelayToken: item.delay, Run: func() { got = append(got, item.ref) }}); err != nil {
			t.Fatal(err)
		}
	}
	if done, err := s.Wait("5s", func() bool { return false }); err != nil || done {
		t.Fatalf("Wait() = %v, %v", done, err)
	}
	if want := []string{"b", "a", "c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("work order %v, want %v", got, want)
	}
}

func TestLocalWaitLeavesWorkBeyondLogicalDeadline(t *testing.T) {
	s := NewLocal("sched-g1", map[string]int{"1": 1, "5s": 5})
	ran := false
	if err := s.Schedule(Work{DelayToken: "5s", Run: func() { ran = true }}); err != nil {
		t.Fatal(err)
	}
	if done, err := s.Wait("1", func() bool { return false }); err != nil || done {
		t.Fatalf("Wait() = %v, %v", done, err)
	}
	if ran || s.Pending() != 1 {
		t.Fatalf("future work ran=%v pending=%d", ran, s.Pending())
	}
}

func TestLocalRebindDropsPriorGenerationQueue(t *testing.T) {
	s := NewLocal("sched-g1", map[string]int{"1": 1})
	if err := s.Schedule(Work{DelayToken: "1", Run: func() { t.Fatal("old generation callback ran") }}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rebind("sched-g2"); err != nil {
		t.Fatal(err)
	}
	if s.BindingRef() != "sched-g2" || !s.ValidateBinding("sched-g2") || s.ValidateBinding("sched-g1") || s.Pending() != 0 {
		t.Fatal("rebind did not rotate and clear local scheduler state")
	}
}
