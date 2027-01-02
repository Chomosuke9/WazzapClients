package wire

import (
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestEveryEvent checks that each event of the model goes over the wire: a
// new one has to be added to events, or it never reaches the other computer.
func TestEveryEvent(t *testing.T) {
	files, _ := filepath.Glob("../../model/*.go")
	re := regexp.MustCompile(`(?m)^func \((\w+)\) isEvent\(\)`)
	// These have ways of their own; MessagesEvent is made by the client, and
	// a call stays on the computer it's on.
	own := []string{"CallEvent", "ChatsEvent", "ScriptEvent", "MessagesEvent", "PrefsEvent"}
	n := 0
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllSubmatch(src, -1) {
			n++
			if name := string(m[1]); events[name] == nil && !slices.Contains(own, name) {
				t.Errorf("%s doesn't go over the wire", name)
			}
		}
	}
	if n < 30 {
		t.Fatalf("found only %d events", n)
	}
}

func TestEvents(t *testing.T) {
	at := time.Date(2026, 12, 28, 9, 30, 0, 123e6, time.FixedZone("", 7*3600))
	for _, e := range []model.Event{
		model.MessageEvent{New: true, Msg: &model.Message{ID: "a", ChatID: "c", Text: "hé\u2068@Budi\u2069", Time: at, Thumb: []byte{1, 2, 255}}},
		model.TransferEvent{Transfer: model.Transfer{ChatID: "c", MsgID: "a", Done: 5, Total: 10, Left: 3 * time.Second}, End: true},
		model.NoticeEvent{Text: "x"},
	} {
		l, ok := EncodeEvent(e)
		if !ok {
			t.Fatalf("%T doesn't go", e)
		}
		data, err := Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		var back Line
		if err := Unmarshal(data, &back); err != nil {
			t.Fatal(err)
		}
		got, err := DecodeEvent(back)
		if err != nil {
			t.Fatal(err)
		}
		if m, ok := got.(model.MessageEvent); ok {
			if !m.Msg.Time.Equal(at) {
				t.Errorf("time %v", m.Msg.Time)
			}
			m.Msg.Time = at
		}
		if !reflect.DeepEqual(got, e) {
			t.Errorf("%T came as %+v, not %+v", e, got, e)
		}
	}
	l, _ := EncodeEvent(model.ScriptEvent{Name: "messages.upsert", Value: func() any { return model.Fields{"b", int64(1), "a", []byte("x")} }})
	e, err := DecodeEvent(l)
	if err != nil {
		t.Fatal(err)
	}
	if v := e.(model.ScriptEvent).Value(); !reflect.DeepEqual(v, model.Fields{"b", int64(1), "a", []byte("x")}) {
		t.Errorf("a script's event came as %#v", v)
	}
}

func TestAny(t *testing.T) {
	node := model.Node{Tag: "iq", Attrs: map[string]string{"to": "x"}, Content: []model.Node{{Tag: "a", Content: []byte{0, 200}}, {Tag: "b"}}}
	for _, v := range []any{
		nil, true, "s", 1.5, int64(1) << 60, []byte{0, 1, 255}, []byte{},
		model.Fields{"z", int64(1), "a", nil},
		[]any{"a", map[string]any{"b": []any{int64(1), []byte("x")}}},
		map[string]any{"$int": "not a number"}, map[string]any{},
		node, []model.Node{node},
	} {
		data, err := MarshalAny(v)
		if err != nil {
			t.Fatalf("%#v: %v", v, err)
		}
		got, err := UnmarshalAny(data)
		if err != nil {
			t.Fatalf("%s: %v", data, err)
		}
		if !reflect.DeepEqual(got, v) {
			t.Errorf("%#v came as %#v (%s)", v, got, data)
		}
	}
	o := model.PayloadOptions{Nodes: []model.Node{node}}
	data, err := Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var back model.PayloadOptions
	if err := Unmarshal(data, &back); err != nil || !reflect.DeepEqual(back, o) {
		t.Errorf("came as %+v: %v", back, err)
	}
}

// A script's BigInt keeps all its digits.
func TestBigInt(t *testing.T) {
	want, _ := new(big.Int).SetString("-123456789012345678901234567890", 10)
	data, err := MarshalAny(map[string]any{"id": want})
	if err != nil {
		t.Fatal(err)
	}
	v, err := UnmarshalAny(data)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := v.(map[string]any)["id"].(*big.Int); !ok || got.Cmp(want) != 0 {
		t.Errorf("%s came as %v", want, v)
	}
}
