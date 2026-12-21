package eventreliability

import "testing"

func TestIdempotentProcess(t *testing.T) {
	c := NewConsumer()
	calls := 0
	ok, err := c.Process("e1", func() error { calls++; return nil })
	if err != nil || !ok || calls != 1 {
		t.Fatalf("first: %v %v %d", ok, err, calls)
	}
	ok, err = c.Process("e1", func() error { calls++; return nil })
	if err != nil || ok || calls != 1 {
		t.Fatalf("second: %v %v %d", ok, err, calls)
	}
	if !c.IsProcessed("e1") {
		t.Fatal("should be processed")
	}
}
