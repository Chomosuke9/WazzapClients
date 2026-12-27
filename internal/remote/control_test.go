package remote

import "testing"

// TestEveryMethod checks that each method of model.Backend can be called
// from another computer, but for those that belong to the app here.
func TestEveryMethod(t *testing.T) {
	for i := range backendType.NumMethod() {
		name := backendType.Method(i).Name
		_, plain := methods[name]
		_, own := calls[name]
		if !plain && !own && name != "Start" && name != "Poll" && name != "Close" {
			t.Errorf("%s can't be called", name)
		}
	}
	for _, name := range append(anywhere, whenAsync...) {
		if _, ok := methods[name]; !ok {
			t.Errorf("there's no %s", name)
		}
	}
}
