package model

import (
	"context"
	"errors"
)

// What the JavaScript a user adds (internal/usercmd: slash commands, bots,
// flows' code) reaches WhatsApp with, besides what the app does itself.

// Fields is an object for a script, or a message as one: its keys, each with
// its value after, in the order the script sees them. A value is nil, a
// bool, a number, a string, []byte, a Fields or a []any of these.
type Fields []any

// Node is a node of a stanza, WhatsApp's binary XML. Content is nil, []Node,
// []byte or a string.
type Node struct {
	Tag     string
	Attrs   map[string]string
	Content any
}

// PayloadOptions is how Backend.SendPayload sends a message.
type PayloadOptions struct {
	// ID is the message's ID, "" for a fresh one.
	ID string
	// Reply is the message it answers, or nil.
	Reply *Message
	// Nodes go into its stanza besides those it needs.
	Nodes []Node
	// To are the only people a status update (sent to StatusChat) goes to;
	// without any, it goes to the audience chosen in Status privacy.
	To []string
	// Expires is the seconds after which it disappears, 0 for the chat's
	// own setting.
	Expires uint32
	// Attrs are set on its stanza over those it has by itself.
	Attrs map[string]string
	// Handle names the file of a channel's post, as its upload did.
	Handle string
	// SameForAll sends every device the message as it is. Without it, a
	// copy button goes in the form each device shows.
	SameForAll bool
}

// StatusChat is the chat ID that status updates are sent to.
const StatusChat = "status@broadcast"

// ScriptEvent is something that happened on WhatsApp, by the name Baileys'
// sock.ev has for it, for scripts alone. It comes only while they listen
// (the ScriptCall "listen"). Value makes what they get, once, if one wants
// it.
type ScriptEvent struct {
	Name  string
	Value func() any
}

func (ScriptEvent) isEvent() {}

// ScriptBackend is the part of a Backend that is only for scripts.
type ScriptBackend interface {
	// ScriptCall does what Baileys' function of that name (one of
	// ScriptCalls) does, and gives what it gives. args and the answer hold
	// what Fields may, args with maps in place of Fields. It blocks: call it
	// off the UI goroutine.
	ScriptCall(ctx context.Context, name string, args []any) (any, error)
	// AltID is a person's other ID: the phone number's JID of a LID, or the
	// LID of one, "" when it isn't known.
	AltID(id string) string
}

// ScriptCalls are the functions of Baileys' sock that ScriptCall does. Those
// that aren't here are done through the rest of Backend, or in JavaScript.
var ScriptCalls = []string{
	// The stanzas themselves.
	"query", "sendNode", "generateMessageTag",
	// Messages.
	"sendReceipt", "sendReceipts", "rejectCall", "createCallLink", "fetchMessageHistory", "requestPlaceholderResend",
	// People.
	"fetchStatus", "fetchDisappearingDuration", "getBusinessProfile", "fetchBlocklist", "presenceSubscribe", "getBotListV2",
	"resolveUsername", "getLIDsForPNs", "getPNForLID",
	// Your profile and privacy.
	"updateProfileStatus", "updateProfileName", "updateProfilePicture", "removeProfilePicture", "fetchPrivacySettings",
	"updateLastSeenPrivacy", "updateOnlinePrivacy", "updateProfilePicturePrivacy", "updateStatusPrivacy", "updateReadReceiptsPrivacy",
	"updateGroupsAddPrivacy", "updateDefaultDisappearingMode", "updateMessagesPrivacy", "updateCallPrivacy",
	// Groups.
	"groupCreate", "groupAcceptInvite", "groupAcceptInviteV4", "groupGetInviteInfo", "groupRequestParticipantsList",
	"groupRequestParticipantsUpdate", "groupToggleEphemeral", "groupMemberAddMode", "groupJoinApprovalMode",
	"groupMemberShareHistoryMode", "updateMemberLabel",
	// Communities.
	"communityCreate", "communityCreateGroup", "communityLinkGroup", "communityUnlinkGroup", "communityFetchLinkedGroups",
	// Channels.
	"newsletterCreate", "newsletterMetadata", "newsletterSubscribers", "newsletterAdminCount", "newsletterFollow", "newsletterUnfollow",
	"newsletterMute", "newsletterUnmute", "newsletterUpdate", "newsletterChangeOwner", "newsletterDemote", "newsletterDelete",
	"newsletterReactMessage", "newsletterFetchMessages", "subscribeNewsletterUpdates",
	// Businesses.
	"getCatalog", "getCollections", "getOrderDetails",
}

// ErrNoStatus is of a group status that isn't stored here
// (Backend.DeleteGroupStatus).
var ErrNoStatus = errors.New("No such group status here.")

// ScriptInternals are the ScriptCalls that aren't Baileys': the app's own
// JavaScript is built on them.
var ScriptInternals = []string{"listen", "upload", "download", "encrypt", "stickerPack"}
