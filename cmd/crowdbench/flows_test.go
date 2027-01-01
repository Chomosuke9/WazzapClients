package main

import "testing"

func TestFlows(t *testing.T) {
	made, err := flows()
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 4 {
		t.Fatalf("%d flows, not 4", len(made))
	}
}
