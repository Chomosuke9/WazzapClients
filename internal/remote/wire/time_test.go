package wire

import (
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Times come in the time zone of the computer they're from.
func TestZone(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	time.Local = time.FixedZone("Jakarta", 7*3600)
	data, _ := Marshal(model.Message{Time: time.Unix(1766973600, 0)})
	time.Local = time.FixedZone("Berlin", 1*3600)
	var m model.Message
	if err := Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if got, want := m.Time.Format("2 Jan 15:04"), time.Unix(1766973600, 0).Format("2 Jan 15:04"); got != want {
		t.Errorf("shows %s, not %s", got, want)
	}
}
