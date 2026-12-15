package logcollector

import "testing"

func TestRingDropsOldest(t *testing.T) {
	c := New(2)
	c.Add("a", "INFO")
	c.Add("b", "INFO")
	c.Add("c", "INFO")

	got := c.List(10)
	if len(got) != 2 {
		t.Fatalf("len(List(10)) = %d, want 2", len(got))
	}
	if got[0].Message != "b" || got[1].Message != "c" {
		t.Fatalf("List(10) messages = %q, %q, want b, c", got[0].Message, got[1].Message)
	}
}

func TestListLimit(t *testing.T) {
	c := New(10)
	c.Add("a", "INFO")
	c.Add("b", "INFO")
	c.Add("c", "INFO")

	got := c.List(1)
	if len(got) != 1 {
		t.Fatalf("len(List(1)) = %d, want 1", len(got))
	}
	if got[0].Message != "c" {
		t.Fatalf("List(1) message = %q, want c", got[0].Message)
	}
}

func TestClear(t *testing.T) {
	c := New(10)
	c.Add("a", "INFO")
	c.Add("b", "WARNING")
	c.Clear()

	if got := c.List(10); len(got) != 0 {
		t.Fatalf("len(List(10)) after Clear = %d, want 0", len(got))
	}
}
