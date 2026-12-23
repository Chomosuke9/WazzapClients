package protojs

import (
	"fmt"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/polymorfa/hypermeow/proto/waE2E"
)

func TestNames(t *testing.T) {
	for name, want := range map[string]string{"Message": "message", "Message.InteractiveMessage.NativeFlowMessage.NativeFlowButton": "message", "WebMessageInfo": "message",
		"WebMessageInfo.StubType": "enum", "PinInChat.Type": "enum", "Message.PinInChatMessage.Type": "enum", "Message.ProtocolMessage.Type": "enum", "Message.PollCreationMessage": "message",
		"MessageAssociation.AssociationType": "enum", "ContextInfo": "message", "HistorySync": "message", "SyncActionValue": "message", "Nope": "", "Message.Nope": ""} {
		if got := Kind(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if e := fmt.Sprint(Enum("PinInChat.Type")); e != "[UNKNOWN_TYPE 0 0 UNKNOWN_TYPE PIN_FOR_ALL 1 1 PIN_FOR_ALL UNPIN_FOR_ALL 2 2 UNPIN_FOR_ALL]" {
		t.Error(e)
	}
}

// What a message is comes first, bytes are bytes and enums numbers; and
// it's written back as it was.
func TestValue(t *testing.T) {
	v, err := Message(`{"messageContextInfo":{"messageSecret":"AQI="},"videoMessage":{"URL":"u","fileSHA256":"AQI=","fileLength":"5","contextInfo":{"stanzaId":"s"}}}`)
	if err != nil || v[0] != "videoMessage" || v[2] != "messageContextInfo" {
		t.Fatal(v, err)
	}
	if got := fmt.Sprint(v[1]); got != "[url u fileSha256 [1 2] fileLength 5 contextInfo [stanzaId s mentionedJid []]]" {
		t.Error(got)
	}
	d, err := Encode("Message", []byte(`{"protocolMessage":{"type":14,"key":{"remoteJid":"x"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	m := new(waE2E.Message)
	if err := proto.Unmarshal(d, m); err != nil || m.GetProtocolMessage().GetType() != waE2E.ProtocolMessage_MESSAGE_EDIT {
		t.Error(m, err)
	}
	if v, err := Decode("Message", d); err != nil || fmt.Sprint(v) != "[protocolMessage [key [remoteJid x] type 14]]" {
		t.Error(v, err)
	}
	if _, err := Encode("Nope", []byte("{}")); err == nil {
		t.Error("wrote a message there isn't")
	}
}
