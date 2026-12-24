// Package protojs has WhatsApp's protobufs as Baileys' JavaScript has them:
// found by the names of its proto object (proto.Message.InteractiveMessage),
// their fields spelled its way (mentionedJid, url), and read from and written
// to JSON and values for scripts.
package protojs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/polymorfa/hypermeow/proto/waAICommon"
	"github.com/polymorfa/hypermeow/proto/waAdv"
	"github.com/polymorfa/hypermeow/proto/waChatLockSettings"
	"github.com/polymorfa/hypermeow/proto/waCommon"
	"github.com/polymorfa/hypermeow/proto/waCompanionReg"
	"github.com/polymorfa/hypermeow/proto/waDeviceCapabilities"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waHistorySync"
	"github.com/polymorfa/hypermeow/proto/waMmsRetry"
	"github.com/polymorfa/hypermeow/proto/waStatusAttributions"
	"github.com/polymorfa/hypermeow/proto/waSyncAction"
	"github.com/polymorfa/hypermeow/proto/waWa6"
	"github.com/polymorfa/hypermeow/proto/waWeb"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// files are where the names are looked for, in this order: Baileys has them
// all in one.
var files = []protoreflect.FileDescriptor{
	waE2E.File_waE2E_WAWebProtobufsE2E_proto, waCommon.File_waCommon_WACommon_proto, waWeb.File_waWeb_WAWebProtobufsWeb_proto,
	waHistorySync.File_waHistorySync_WAWebProtobufsHistorySync_proto, waSyncAction.File_waSyncAction_WAWebProtobufSyncAction_proto,
	waAICommon.File_waAICommon_WAWebProtobufsAICommon_proto, waCompanionReg.File_waCompanionReg_WACompanionReg_proto,
	waMmsRetry.File_waMmsRetry_WAMmsRetry_proto, waAdv.File_waAdv_WAAdv_proto, waWa6.File_waWa6_WAWebProtobufsWa6_proto,
	waStatusAttributions.File_waStatusAttributions_WAStatusAttributions_proto,
	waChatLockSettings.File_waChatLockSettings_WAWebProtobufsChatLockSettings_proto,
	waDeviceCapabilities.File_waDeviceCapabilities_WAWebProtobufsDeviceCapabilities_proto,
}

// renamed are the types Baileys has under another name.
var renamed = map[string]string{"PinInChat": "PinInChatMessage"}

// find is the message or enum a dotted name of proto's stands for, or nil.
// One that Baileys nests in Message may be on its own in hypermeow's.
func find(path string) protoreflect.Descriptor {
	names := strings.Split(path, ".")
	if len(names) > 1 && names[0] == "PinInChat" {
		names = append([]string{"Message", renamed[names[0]]}, names[1:]...)
	}
	var in protoreflect.MessageDescriptor
	for i, n := range names {
		var d protoreflect.Descriptor
		if in != nil {
			if x := in.Messages().ByName(protoreflect.Name(n)); x != nil {
				d = x
			} else if x := in.Enums().ByName(protoreflect.Name(n)); x != nil {
				d = x
			}
		}
		if d == nil {
			d = top(n)
		}
		if d == nil && renamed[n] != "" {
			d = top(renamed[n])
		}
		if d == nil || i == len(names)-1 {
			return d
		}
		m, ok := d.(protoreflect.MessageDescriptor)
		if !ok {
			return nil
		}
		in = m
	}
	return nil
}

func top(name string) protoreflect.Descriptor {
	for _, f := range files {
		if x := f.Messages().ByName(protoreflect.Name(name)); x != nil {
			return x
		}
		if x := f.Enums().ByName(protoreflect.Name(name)); x != nil {
			return x
		}
	}
	return nil
}

// Kind is what a name of proto's is: "message", "enum" or "".
func Kind(path string) string {
	switch find(path).(type) {
	case protoreflect.MessageDescriptor:
		return "message"
	case protoreflect.EnumDescriptor:
		return "enum"
	}
	return ""
}

// Enum is an enum's names and numbers, each a key for the other.
func Enum(path string) model.Fields {
	e, _ := find(path).(protoreflect.EnumDescriptor)
	if e == nil {
		return nil
	}
	var out model.Fields
	for i := range e.Values().Len() {
		v := e.Values().Get(i)
		out = append(out, string(v.Name()), int64(v.Number()), fmt.Sprint(v.Number()), string(v.Name()))
	}
	return out
}

func newMessage(path string) (proto.Message, error) {
	md, _ := find(path).(protoreflect.MessageDescriptor)
	if md == nil {
		return nil, fmt.Errorf("there's no %s", path)
	}
	if path == "Message" {
		return new(waE2E.Message), nil
	}
	return dynamicpb.NewMessage(md), nil
}

// Encode writes a message given as JSON, in either spelling.
func Encode(path string, body []byte) ([]byte, error) {
	m, err := newMessage(path)
	if err != nil {
		return nil, err
	}
	if err := Unmarshal(body, m); err != nil {
		return nil, err
	}
	return proto.Marshal(m)
}

// Decode reads an encoded message as a script's value.
func Decode(path string, data []byte) (model.Fields, error) {
	m, err := newMessage(path)
	if err != nil {
		return nil, err
	}
	if err := proto.Unmarshal(data, m); err != nil {
		return nil, err
	}
	return Value(m), nil
}

// Unmarshal reads a message's JSON into m. Fields may be spelled as Baileys
// does (mentionedJid, fileSha256) or as hypermeow's protobufs do
// (mentionedJID, fileSHA256).
func Unmarshal(body []byte, m proto.Message) error {
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return fmt.Errorf("Invalid message JSON: %w", err)
	}
	spell(v, m.ProtoReflect().Descriptor(), 0)
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := (protojson.UnmarshalOptions{RecursionLimit: 64}).Unmarshal(data, m); err != nil {
		return fmt.Errorf("Invalid message: %w", err)
	}
	return nil
}

// Message reads a chat message's JSON (Backend.MessagePayload's) as a
// script's value.
func Message(body string) (model.Fields, error) {
	m := new(waE2E.Message)
	if err := Unmarshal([]byte(body), m); err != nil {
		return nil, err
	}
	if proto.Size(m) == 0 {
		return nil, errors.New("The message is empty.")
	}
	return Value(m), nil
}

// spell renames the fields of a message's JSON, in place, to the protobuf's
// spelling, whatever their case and underscores.
func spell(v any, md protoreflect.MessageDescriptor, depth int) {
	m, ok := v.(map[string]any)
	if !ok || depth > 64 {
		return // the decoder says what's wrong
	}
	known := foldedFields(md)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for _, k := range keys {
		f := known[fold(k)]
		if f == nil {
			continue
		}
		val := m[k]
		if k != f.JSONName() {
			if _, taken := m[f.JSONName()]; !taken {
				delete(m, k)
				m[f.JSONName()] = val
			}
		}
		if f.Message() == nil || f.IsMap() {
			continue
		}
		if l, ok := val.([]any); ok {
			for _, x := range l {
				spell(x, f.Message(), depth+1)
			}
		} else {
			spell(val, f.Message(), depth+1)
		}
	}
}

// Prune takes out of a message's JSON values (v, of the type path names) the
// fields that type doesn't have, and gives their names: Baileys leaves them
// out of what it sends, and scripts put their own on messages. The ones a
// message's key comes with (remoteJidAlt, senderPn) go without a word. A kind
// of message that doesn't exist stays, and is an error when it's read.
func Prune(path string, v any) (dropped []string) {
	if md, _ := find(path).(protoreflect.MessageDescriptor); md != nil {
		prune(v, md, "", 0, &dropped)
	}
	return dropped
}

func prune(v any, md protoreflect.MessageDescriptor, at string, depth int, dropped *[]string) {
	m, ok := v.(map[string]any)
	if !ok || depth > 64 {
		return
	}
	known := foldedFields(md)
	for _, k := range slices.Sorted(maps.Keys(m)) {
		f := known[fold(k)]
		if f == nil {
			switch md.FullName() {
			case (*waE2E.Message)(nil).ProtoReflect().Descriptor().FullName():
				continue
			case (*waCommon.MessageKey)(nil).ProtoReflect().Descriptor().FullName():
			default:
				*dropped = append(*dropped, at+k)
			}
			delete(m, k)
			continue
		}
		if f.Message() == nil || f.IsMap() {
			continue
		}
		if l, ok := m[k].([]any); ok {
			for _, x := range l {
				prune(x, f.Message(), at+k+".", depth+1, dropped)
			}
		} else {
			prune(m[k], f.Message(), at+k+".", depth+1, dropped)
		}
	}
}

func fold(s string) string { return strings.ToLower(strings.ReplaceAll(s, "_", "")) }

var folded sync.Map // of foldedFields, by the message's full name

func foldedFields(md protoreflect.MessageDescriptor) map[string]protoreflect.FieldDescriptor {
	if x, ok := folded.Load(md.FullName()); ok {
		return x.(map[string]protoreflect.FieldDescriptor)
	}
	out := make(map[string]protoreflect.FieldDescriptor, md.Fields().Len())
	for i := range md.Fields().Len() {
		f := md.Fields().Get(i)
		out[fold(f.JSONName())] = f
	}
	folded.Store(md.FullName(), out)
	return out
}

// beside are the fields of a message that say something about it. Bots read
// what a message is from its first key, so these come after it.
var beside = map[protoreflect.Name]bool{"messageContextInfo": true, "senderKeyDistributionMessage": true}

// Value is a message as a script's value: bytes are bytes, enums numbers,
// and what isn't set is left out.
func Value(m proto.Message) model.Fields { return fields(m.ProtoReflect(), 0) }

func fields(m protoreflect.Message, depth int) model.Fields {
	out := model.Fields{}
	if depth > 64 {
		return out
	}
	var last model.Fields
	fs := m.Descriptor().Fields()
	for i := range fs.Len() {
		f := fs.Get(i)
		if !m.Has(f) {
			continue
		}
		v, name := m.Get(f), Spelled(f.JSONName())
		var x any
		switch {
		case f.IsMap():
			o := model.Fields{}
			v.Map().Range(func(k protoreflect.MapKey, v protoreflect.Value) bool {
				o = append(o, k.String(), value(f.MapValue(), v, depth))
				return true
			})
			x = o
		case f.IsList():
			l := make([]any, v.List().Len())
			for i := range l {
				l[i] = value(f, v.List().Get(i), depth)
			}
			x = l
		default:
			x = value(f, v, depth)
		}
		if depth == 0 && beside[f.Name()] {
			last = append(last, name, x)
			continue
		}
		out = append(out, name, x)
	}
	if m.Descriptor().Name() == "ContextInfo" && !m.Has(fs.ByName("mentionedJID")) {
		// protobuf.js gives an empty list, which bots look in without asking.
		out = append(out, "mentionedJid", []any{})
	}
	return append(out, last...)
}

func value(f protoreflect.FieldDescriptor, v protoreflect.Value, depth int) any {
	switch f.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return fields(v.Message(), depth+1)
	case protoreflect.EnumKind:
		return int64(v.Enum())
	case protoreflect.BytesKind:
		return v.Bytes()
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return v.Int()
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return int64(v.Uint())
	}
	return v.Interface()
}

// keyRe finds the keys of a payload's JSON, which protojson writes one to a
// line.
var keyRe = regexp.MustCompile(`(?m)^(\s*)"(\w+)":`)

// SpelledJSON is a payload's JSON with its keys as Baileys spells them.
func SpelledJSON(payload string) string {
	return keyRe.ReplaceAllStringFunc(payload, func(s string) string {
		m := keyRe.FindStringSubmatch(s)
		return m[1] + `"` + Spelled(m[2]) + `":`
	})
}

// Spelled is a field's name as Baileys spells it: a run of capitals is a
// word, so JPEGThumbnail is jpegThumbnail, and URL url.
func Spelled(s string) string {
	rs := []rune(s)
	out := make([]rune, len(rs))
	for i, c := range rs {
		out[i] = c
		if !unicode.IsUpper(c) {
			continue
		}
		starts := i+1 < len(rs) && unicode.IsLower(rs[i+1]) // a word
		if i == 0 || unicode.IsUpper(rs[i-1]) && !starts {
			out[i] = unicode.ToLower(c)
		}
	}
	return string(out)
}
